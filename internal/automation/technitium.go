package automation

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultProviderTimeoutSeconds = 10
	maxProviderTimeoutSeconds     = 120
	maxTestResponseBytes          = 1 << 20
	maxTechnitiumAPIResponseBytes = 16 << 20

	homaManagedCommentPrefix = "homa:managed:"
)

// TechnitiumProvider integrates Homa with Technitium DNS Server's HTTP REST API.
type TechnitiumProvider struct {
	baseClient *http.Client
}

// NewTechnitiumProvider creates a Technitium DNS automation provider.
func NewTechnitiumProvider(httpClient *http.Client) *TechnitiumProvider {
	return &TechnitiumProvider{
		baseClient: httpClient,
	}
}

// Descriptor returns metadata and configuration/secret schema for Technitium DNS.
func (p *TechnitiumProvider) Descriptor() ProviderDescriptor {
	return ProviderDescriptor{
		Type:             ProviderTypeTechnitiumDNS,
		DisplayName:      "Technitium DNS",
		Category:         CategoryDNS,
		Description:      "Manage authoritative DNS records via Technitium DNS Server's HTTP REST API while preserving unmanaged entries.",
		SupportsAutoSync: true,
		ConfigFields: []ConfigFieldSchema{
			{
				Key:         "base_url",
				Label:       "Server Base URL",
				Type:        "url",
				Required:    true,
				Placeholder: "http://10.0.10.2:5380",
				Description: "HTTP or HTTPS base URL of your Technitium DNS Server admin console.",
			},
			{
				Key:          "insecure_skip_verify",
				Label:        "Skip TLS Verification",
				Type:         "boolean",
				Required:     false,
				DefaultValue: "false",
				Description:  "Allow self-signed HTTPS certificates on local homelab networks.",
			},
			{
				Key:          "timeout_seconds",
				Label:        "Request Timeout (seconds)",
				Type:         "number",
				Required:     false,
				Placeholder:  "10",
				DefaultValue: "10",
				Description:  "HTTP timeout for API requests (1–120 seconds).",
			},
		},
		SecretFields: []SecretFieldSchema{
			{
				Key:         "api_token",
				Label:       "API Token",
				Multiline:   false,
				Required:    true,
				Placeholder: "Enter Technitium API token",
				Description: "Non-expiring API token created in Technitium DNS (Administration → Sessions).",
			},
		},
	}
}

// ValidateConfig validates Technitium DNS target configuration and required credentials.
func (p *TechnitiumProvider) ValidateConfig(config map[string]any, configuredSecrets map[string]bool) error {
	baseURLRaw, err := requiredStringConfig(config, "base_url")
	if err != nil {
		return err
	}
	if err := validateHTTPURL("base_url", baseURLRaw); err != nil {
		return err
	}

	if _, err := optionalBoolConfig(config, "insecure_skip_verify"); err != nil {
		return err
	}
	if _, err := optionalTimeoutConfig(config, "timeout_seconds"); err != nil {
		return err
	}

	if !configuredSecrets["api_token"] {
		return fmt.Errorf("%w: api_token secret is required for Technitium DNS targets", ErrValidation)
	}
	return nil
}

// TestConnection performs a read-only Technitium zones listing call to verify reachability
// and API token authentication without mutating remote DNS state.
func (p *TechnitiumProvider) TestConnection(ctx context.Context, target TargetRuntime) (ConnectionTestResult, error) {
	finish := newConnectionTestFinish()

	baseURLRaw, err := requiredStringConfig(target.Config, "base_url")
	if err != nil {
		return finish(false, err.Error(), nil), nil
	}
	token := strings.TrimSpace(target.Secrets["api_token"])
	if token == "" {
		return finish(false, "API token is missing for this Technitium DNS target.", nil), nil
	}

	skipVerify, _ := optionalBoolConfig(target.Config, "insecure_skip_verify")
	timeoutSec, _ := optionalTimeoutConfig(target.Config, "timeout_seconds")

	parsedBase, err := url.Parse(strings.TrimRight(baseURLRaw, "/"))
	if err != nil {
		return finish(false, "Invalid Technitium base_url.", nil), nil
	}
	endpoint := *parsedBase
	endpoint.Path = strings.TrimRight(parsedBase.Path, "/") + "/api/zones/list"
	q := endpoint.Query()
	q.Set("token", token)
	endpoint.RawQuery = q.Encode()

	client := buildHTTPClient(p.baseClient, time.Duration(timeoutSec)*time.Second, skipVerify)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return finish(false, "Failed to construct Technitium connectivity request.", nil), nil
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return finish(false, fmt.Sprintf("Failed to reach Technitium DNS at %s: %s", parsedBase.Host, sanitizeHTTPError(err, token)), nil), nil
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxTestResponseBytes))
	if err != nil {
		return finish(false, "Connected to Technitium DNS, but failed to read response body.", nil), nil
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return finish(false, fmt.Sprintf("Technitium DNS rejected authentication (HTTP %d).", resp.StatusCode), map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		}), nil
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return finish(false, fmt.Sprintf("Technitium DNS returned unexpected HTTP status %d.", resp.StatusCode), map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		}), nil
	}

	var envelope struct {
		Status       string `json:"status"`
		ErrorMessage string `json:"errorMessage"`
		Response     struct {
			Zones []json.RawMessage `json:"zones"`
		} `json:"response"`
	}
	if err := json.Unmarshal(bodyBytes, &envelope); err != nil {
		return finish(false, "Technitium DNS responded with invalid JSON; verify the server URL points to Technitium's HTTP API.", map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		}), nil
	}

	switch strings.ToLower(strings.TrimSpace(envelope.Status)) {
	case "ok":
		zoneCount := len(envelope.Response.Zones)
		return finish(
			true,
			fmt.Sprintf("Connected to Technitium DNS (%d zones visible).", zoneCount),
			map[string]string{
				"endpoint":    parsedBase.Host,
				"zones_count": strconv.Itoa(zoneCount),
			},
		), nil
	case "invalid-token":
		msg := strings.TrimSpace(envelope.ErrorMessage)
		if msg == "" {
			msg = "Invalid API token."
		}
		return finish(false, fmt.Sprintf("Authentication failed: %s", msg), map[string]string{
			"api_status": envelope.Status,
		}), nil
	default:
		msg := strings.TrimSpace(envelope.ErrorMessage)
		if msg == "" {
			msg = fmt.Sprintf("API returned status %q.", envelope.Status)
		}
		return finish(false, fmt.Sprintf("Technitium DNS API error: %s", msg), map[string]string{
			"api_status": envelope.Status,
		}), nil
	}
}

type techDNSRecord struct {
	RecordID string `json:"record_id,omitempty"`
	Zone     string `json:"zone"`
	FQDN     string `json:"fqdn"`
	Type     string `json:"record_type"`
	Value    string `json:"value"`
	TTL      int    `json:"ttl"`
	Comments string `json:"comments,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

func (r techDNSRecord) toMap() map[string]any {
	m := map[string]any{
		"zone":        r.Zone,
		"fqdn":        r.FQDN,
		"record_type": r.Type,
		"value":       r.Value,
		"ttl":         r.TTL,
	}
	if r.RecordID != "" {
		m["record_id"] = r.RecordID
	}
	if r.Comments != "" {
		m["comments"] = r.Comments
	}
	if r.Disabled {
		m["disabled"] = true
	}
	return m
}

func techDNSRecordFromMap(m map[string]any) techDNSRecord {
	if m == nil {
		return techDNSRecord{}
	}
	ttl := 300
	if v, err := optionalIntConfig(m, "ttl", 300); err == nil && v > 0 {
		ttl = v
	}
	disabled, _ := optionalBoolConfig(m, "disabled")
	return techDNSRecord{
		RecordID: strings.TrimSpace(stringFromMap(m, "record_id")),
		Zone:     strings.ToLower(strings.TrimSuffix(strings.TrimSpace(stringFromMap(m, "zone")), ".")),
		FQDN:     strings.ToLower(strings.TrimSuffix(strings.TrimSpace(stringFromMap(m, "fqdn")), ".")),
		Type:     strings.ToUpper(strings.TrimSpace(stringFromMap(m, "record_type"))),
		Value:    normalizeDNSValue(strings.ToUpper(strings.TrimSpace(stringFromMap(m, "record_type"))), stringFromMap(m, "value")),
		TTL:      ttl,
		Comments: strings.TrimSpace(stringFromMap(m, "comments")),
		Disabled: disabled,
	}
}

// RenderDesiredState renders deterministic managed DNS records from Homa's inventory snapshot.
func (p *TechnitiumProvider) RenderDesiredState(_ context.Context, _ TargetRuntime, snapshot InventorySnapshot) (DesiredState, error) {
	zones := extractStringSlice(snapshot.Data, "zones")
	sort.Strings(zones)

	rawRecords := extractMapSlice(snapshot.Data, "records")
	records := make([]techDNSRecord, 0, len(rawRecords))
	for _, raw := range rawRecords {
		rec := techDNSRecordFromMap(raw)
		if rec.Zone == "" || rec.FQDN == "" || rec.Type == "" || rec.Value == "" {
			continue
		}
		if rec.RecordID != "" {
			rec.Comments = formatHomaManagedComment(rec.RecordID)
		}
		records = append(records, rec)
	}

	sortTechRecords(records)

	resources := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		resources = append(resources, rec.toMap())
	}

	checksum := computeCanonicalChecksum(map[string]any{
		"zones":   zones,
		"records": records,
	})

	return DesiredState{
		Format:    "dns_records",
		Resources: resources,
		Checksum:  checksum,
		Metadata: map[string]any{
			"zones": zones,
		},
	}, nil
}

// InspectRemoteState reads configured zones and their live DNS records from Technitium's HTTP REST API.
func (p *TechnitiumProvider) InspectRemoteState(ctx context.Context, target TargetRuntime) (RemoteState, error) {
	zones := extractStringSlice(target.Scope, "zones")
	sort.Strings(zones)
	now := time.Now().UTC()

	if len(zones) == 0 {
		checksum := computeCanonicalChecksum(map[string]any{
			"zones":   []string{},
			"records": []techDNSRecord{},
		})
		return RemoteState{
			Format:    "dns_records",
			Resources: []map[string]any{},
			Checksum:  checksum,
			FetchedAt: now,
			Metadata: map[string]any{
				"zones": []string{},
			},
		}, nil
	}

	tc, err := p.newClient(target)
	if err != nil {
		return RemoteState{}, err
	}

	// Verify configured zones exist on the Technitium server first.
	visibleZones, err := tc.listZones(ctx)
	if err != nil {
		return RemoteState{}, err
	}

	remoteRecords := make([]techDNSRecord, 0)
	for _, zoneName := range zones {
		if !visibleZones[zoneName] {
			return RemoteState{}, fmt.Errorf("zone %q was not found on Technitium DNS server %s", zoneName, tc.baseURL.Host)
		}
		zoneRecs, fetchErr := tc.fetchZoneRecords(ctx, zoneName)
		if fetchErr != nil {
			return RemoteState{}, fetchErr
		}
		remoteRecords = append(remoteRecords, zoneRecs...)
	}

	sortTechRecords(remoteRecords)

	resources := make([]map[string]any, 0, len(remoteRecords))
	for _, rec := range remoteRecords {
		resources = append(resources, rec.toMap())
	}

	checksum := computeCanonicalChecksum(map[string]any{
		"zones":   zones,
		"records": remoteRecords,
	})

	return RemoteState{
		Format:    "dns_records",
		Resources: resources,
		Checksum:  checksum,
		FetchedAt: now,
		Metadata: map[string]any{
			"zones": zones,
		},
	}, nil
}

// ComputePlan compares Homa desired DNS records against live Technitium records, preserving unmanaged entries
// and classifying intentional updates vs external drift.
func (p *TechnitiumProvider) ComputePlan(_ context.Context, target TargetRuntime, desired DesiredState, remote RemoteState) (PlanResult, error) {
	desiredRecs := make([]techDNSRecord, 0, len(desired.Resources))
	for _, m := range desired.Resources {
		desiredRecs = append(desiredRecs, techDNSRecordFromMap(m))
	}
	remoteRecs := make([]techDNSRecord, 0, len(remote.Resources))
	for _, m := range remote.Resources {
		remoteRecs = append(remoteRecs, techDNSRecordFromMap(m))
	}

	unmanagedIDs := extractStringBoolMap(target.Scope, "unmanaged_record_ids")
	unmanagedKeys := extractStringBoolMap(target.Scope, "unmanaged_record_keys")

	lastAppliedRecs := make([]techDNSRecord, 0)
	for _, m := range extractMapSlice(target.Scope, "last_applied") {
		lastAppliedRecs = append(lastAppliedRecs, techDNSRecordFromMap(m))
	}
	lastAppliedByID := make(map[string]techDNSRecord, len(lastAppliedRecs))
	lastAppliedByTuple := make(map[string]techDNSRecord, len(lastAppliedRecs))
	lastAppliedByNameType := make(map[string]bool, len(lastAppliedRecs))
	for _, rec := range lastAppliedRecs {
		if rec.RecordID != "" {
			lastAppliedByID[rec.RecordID] = rec
		}
		lastAppliedByTuple[recordTupleKey(rec)] = rec
		lastAppliedByNameType[recordNameTypeKey(rec)] = true
	}

	matchedDesired := make([]bool, len(desiredRecs))
	matchedRemote := make([]bool, len(remoteRecs))
	changes := make([]ResourceChange, 0)
	unmanaged := make([]ResourceChange, 0)

	// Pass 1: Match by embedded homa:managed:<record_id> comment when zone + fqdn + type still match.
	remoteByManagedID := make(map[string][]int)
	for rIdx, rRec := range remoteRecs {
		if id, ok := parseHomaManagedComment(rRec.Comments); ok {
			remoteByManagedID[id] = append(remoteByManagedID[id], rIdx)
		}
	}
	for dIdx, dRec := range desiredRecs {
		if dRec.RecordID == "" {
			continue
		}
		for _, rIdx := range remoteByManagedID[dRec.RecordID] {
			if matchedRemote[rIdx] {
				continue
			}
			rRec := remoteRecs[rIdx]
			if rRec.Zone == dRec.Zone && rRec.FQDN == dRec.FQDN && rRec.Type == dRec.Type {
				matchedDesired[dIdx] = true
				matchedRemote[rIdx] = true
				changes = append(changes, buildMatchedRecordChange(dRec, rRec, lastAppliedByID))
				break
			}
		}
	}

	// Pass 2: Match exact (zone, fqdn, type, value) among remaining records.
	for dIdx, dRec := range desiredRecs {
		if matchedDesired[dIdx] {
			continue
		}
		for rIdx, rRec := range remoteRecs {
			if matchedRemote[rIdx] {
				continue
			}
			if rRec.Zone == dRec.Zone && rRec.FQDN == dRec.FQDN && rRec.Type == dRec.Type && rRec.Value == dRec.Value {
				matchedDesired[dIdx] = true
				matchedRemote[rIdx] = true
				changes = append(changes, buildMatchedRecordChange(dRec, rRec, lastAppliedByID))
				break
			}
		}
	}

	// Pass 3: Match unique remaining (zone, fqdn, type) pairs ONLY for Homa-managed or previously-applied
	// entries (so pre-existing unmanaged records sharing the same FQDN/type are NEVER clobbered).
	remDesiredByKey := make(map[string][]int)
	for dIdx, dRec := range desiredRecs {
		if !matchedDesired[dIdx] {
			k := recordNameTypeKey(dRec)
			remDesiredByKey[k] = append(remDesiredByKey[k], dIdx)
		}
	}
	remRemoteByKey := make(map[string][]int)
	for rIdx, rRec := range remoteRecs {
		if matchedRemote[rIdx] {
			continue
		}
		managedID, hasManagedTag := parseHomaManagedComment(rRec.Comments)
		if (hasManagedTag && unmanagedIDs[managedID]) || unmanagedKeys[recordTupleKey(rRec)] {
			continue
		}
		k := recordNameTypeKey(rRec)
		if hasManagedTag || lastAppliedByNameType[k] {
			remRemoteByKey[k] = append(remRemoteByKey[k], rIdx)
		}
	}
	for k, dIndices := range remDesiredByKey {
		rIndices := remRemoteByKey[k]
		if len(dIndices) == 1 && len(rIndices) == 1 {
			dIdx := dIndices[0]
			rIdx := rIndices[0]
			matchedDesired[dIdx] = true
			matchedRemote[rIdx] = true
			changes = append(changes, buildMatchedRecordChange(desiredRecs[dIdx], remoteRecs[rIdx], lastAppliedByID))
		}
	}

	// Pass 4: Remaining unmatched desired records -> creates (external_drift only if previously applied
	// with the same zone, fqdn, and type, avoiding false drift on intentional Homa renames/type changes).
	for dIdx, dRec := range desiredRecs {
		if matchedDesired[dIdx] {
			continue
		}
		prev, hadPrev := lastAppliedByID[dRec.RecordID]
		externallyDeleted := hadPrev && prev.Zone == dRec.Zone && prev.FQDN == dRec.FQDN && prev.Type == dRec.Type
		summary := fmt.Sprintf("Create %s %s → %s (TTL %ds)", dRec.Type, dRec.FQDN, dRec.Value, dRec.TTL)
		if externallyDeleted {
			summary = fmt.Sprintf("Drift: recreate externally deleted %s %s → %s (TTL %ds)", dRec.Type, dRec.FQDN, dRec.Value, dRec.TTL)
		}
		changes = append(changes, ResourceChange{
			Action:        ActionCreate,
			ResourceType:  "dns_record",
			ResourceKey:   dnsResourceKey(dRec),
			Summary:       summary,
			After:         dRec.toMap(),
			ExternalDrift: externallyDeleted,
		})
	}

	// Pass 5: Remaining unmatched remote records -> delete ONLY if Homa-managed and not released to unmanaged; otherwise preserve as unmanaged!
	for rIdx, rRec := range remoteRecs {
		if matchedRemote[rIdx] {
			continue
		}
		managedID, hasManagedTag := parseHomaManagedComment(rRec.Comments)
		_, wasInLastApplied := lastAppliedByTuple[recordTupleKey(rRec)]

		releasedToUnmanaged := (hasManagedTag && unmanagedIDs[managedID]) || unmanagedKeys[recordTupleKey(rRec)]
		if (hasManagedTag || wasInLastApplied) && !releasedToUnmanaged {
			changes = append(changes, ResourceChange{
				Action:        ActionDelete,
				ResourceType:  "dns_record",
				ResourceKey:   dnsResourceKey(rRec),
				Summary:       fmt.Sprintf("Delete %s %s (%s)", rRec.Type, rRec.FQDN, rRec.Value),
				Before:        rRec.toMap(),
				ExternalDrift: false,
			})
			continue
		}

		unmanaged = append(unmanaged, ResourceChange{
			Action:        ActionUnmanaged,
			ResourceType:  "dns_record",
			ResourceKey:   dnsResourceKey(rRec),
			Summary:       fmt.Sprintf("Unmanaged %s %s → %s (TTL %ds)", rRec.Type, rRec.FQDN, rRec.Value, rRec.TTL),
			Before:        rRec.toMap(),
			ExternalDrift: false,
		})
	}

	sortResourceChanges(changes)
	sortResourceChanges(unmanaged)

	var summary PlanSummary
	for _, ch := range changes {
		switch ch.Action {
		case ActionCreate:
			summary.Creates++
		case ActionUpdate:
			summary.Updates++
		case ActionDelete:
			summary.Deletes++
		case ActionNoOp:
			summary.NoOps++
		}
		if ch.ExternalDrift {
			summary.Drifts++
		}
	}
	summary.Unmanaged = len(unmanaged)

	return PlanResult{
		Changes:         changes,
		Unmanaged:       unmanaged,
		HasChanges:      summary.Creates+summary.Updates+summary.Deletes > 0,
		HasDrift:        summary.Drifts > 0,
		DesiredChecksum: desired.Checksum,
		RemoteChecksum:  remote.Checksum,
		Summary:         summary,
	}, nil
}

// ApplyPlan executes creates, updates, and deletes from a reviewed PlanResult against Technitium's HTTP REST API.
func (p *TechnitiumProvider) ApplyPlan(ctx context.Context, target TargetRuntime, plan PlanResult, emit func(ProgressEvent)) (ApplyResult, error) {
	actionable := make([]ResourceChange, 0, len(plan.Changes))
	// Order deletes first, then updates, then creates to prevent CNAME/A conflicts.
	for _, actionOrder := range []string{ActionDelete, ActionUpdate, ActionCreate} {
		for _, ch := range plan.Changes {
			if ch.Action == actionOrder {
				actionable = append(actionable, ch)
			}
		}
	}

	result := ApplyResult{
		Changes: make([]ResourceChange, 0, len(actionable)),
	}
	total := len(actionable)
	if total == 0 {
		if emit != nil {
			emit(ProgressEvent{
				Timestamp: time.Now().UTC(),
				Level:     "info",
				Message:   "No actionable DNS record changes to apply.",
				Completed: 0,
				Total:     0,
			})
		}
		return result, nil
	}

	tc, err := p.newClient(target)
	if err != nil {
		return result, err
	}

	for idx, ch := range actionable {
		if emit != nil {
			emit(ProgressEvent{
				Timestamp:   time.Now().UTC(),
				Level:       "info",
				ResourceKey: ch.ResourceKey,
				Message:     fmt.Sprintf("Applying [%d/%d]: %s", idx+1, total, ch.Summary),
				Completed:   idx,
				Total:       total,
			})
		}

		var stepErr error
		switch ch.Action {
		case ActionCreate:
			afterRec := techDNSRecordFromMap(ch.After)
			stepErr = tc.addRecord(ctx, afterRec)
		case ActionUpdate:
			beforeRec := techDNSRecordFromMap(ch.Before)
			afterRec := techDNSRecordFromMap(ch.After)
			stepErr = tc.updateRecord(ctx, beforeRec, afterRec)
		case ActionDelete:
			beforeRec := techDNSRecordFromMap(ch.Before)
			stepErr = tc.deleteRecord(ctx, beforeRec)
		}

		if stepErr != nil {
			result.Failed++
			if emit != nil {
				emit(ProgressEvent{
					Timestamp:   time.Now().UTC(),
					Level:       "error",
					ResourceKey: ch.ResourceKey,
					Message:     fmt.Sprintf("Failed %s: %s", ch.Summary, stepErr.Error()),
					Completed:   idx,
					Total:       total,
				})
			}
			return result, stepErr
		}

		result.Applied++
		result.Changes = append(result.Changes, ch)
		if emit != nil {
			emit(ProgressEvent{
				Timestamp:   time.Now().UTC(),
				Level:       "info",
				ResourceKey: ch.ResourceKey,
				Message:     fmt.Sprintf("Completed [%d/%d]: %s", idx+1, total, ch.Summary),
				Completed:   idx + 1,
				Total:       total,
			})
		}
	}

	return result, nil
}

type technitiumClient struct {
	httpClient *http.Client
	baseURL    *url.URL
	token      string
}

func (p *TechnitiumProvider) newClient(target TargetRuntime) (*technitiumClient, error) {
	baseURLRaw, err := requiredStringConfig(target.Config, "base_url")
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(target.Secrets["api_token"])
	if token == "" {
		return nil, errors.New("API token is missing for Technitium DNS target")
	}
	skipVerify, _ := optionalBoolConfig(target.Config, "insecure_skip_verify")
	timeoutSec, _ := optionalTimeoutConfig(target.Config, "timeout_seconds")

	parsedBase, err := url.Parse(strings.TrimRight(baseURLRaw, "/"))
	if err != nil {
		return nil, errors.New("invalid Technitium base_url")
	}
	return &technitiumClient{
		httpClient: buildHTTPClient(p.baseClient, time.Duration(timeoutSec)*time.Second, skipVerify),
		baseURL:    parsedBase,
		token:      token,
	}, nil
}

func (c *technitiumClient) do(ctx context.Context, method, apiPath string, params url.Values, out any) error {
	endpoint := *c.baseURL
	endpoint.Path = strings.TrimRight(c.baseURL.Path, "/") + apiPath

	form := url.Values{}
	for k, vals := range params {
		for _, v := range vals {
			form.Add(k, v)
		}
	}
	form.Set("token", c.token)

	var (
		req *http.Request
		err error
	)
	if method == http.MethodGet {
		endpoint.RawQuery = form.Encode()
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, endpoint.String(), strings.NewReader(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	if err != nil {
		return fmt.Errorf("construct Technitium request for %s: %s", apiPath, sanitizeHTTPError(err, c.token))
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("technitium API request %s failed: %s", apiPath, sanitizeHTTPError(err, c.token))
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxTechnitiumAPIResponseBytes))
	if err != nil {
		return fmt.Errorf("read Technitium response for %s: %w", apiPath, err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("technitium DNS rejected authentication (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("technitium DNS returned HTTP %d for %s", resp.StatusCode, apiPath)
	}

	var envelope struct {
		Status       string          `json:"status"`
		ErrorMessage string          `json:"errorMessage"`
		Response     json.RawMessage `json:"response"`
	}
	if err := json.Unmarshal(bodyBytes, &envelope); err != nil {
		return fmt.Errorf("invalid JSON response from Technitium DNS (%s)", apiPath)
	}

	status := strings.ToLower(strings.TrimSpace(envelope.Status))
	if status != "ok" {
		msg := strings.TrimSpace(envelope.ErrorMessage)
		if msg == "" {
			msg = fmt.Sprintf("API status %q", envelope.Status)
		}
		return fmt.Errorf("technitium DNS error on %s: %s", apiPath, msg)
	}

	if out != nil && len(envelope.Response) > 0 {
		if err := json.Unmarshal(envelope.Response, out); err != nil {
			return fmt.Errorf("decode Technitium response for %s: %w", apiPath, err)
		}
	}
	return nil
}

func (c *technitiumClient) listZones(ctx context.Context) (map[string]bool, error) {
	var resp struct {
		Zones []struct {
			Name string `json:"name"`
		} `json:"zones"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/zones/list", nil, &resp); err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(resp.Zones))
	for _, z := range resp.Zones {
		name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(z.Name), "."))
		if name != "" {
			out[name] = true
		}
	}
	return out, nil
}

func (c *technitiumClient) fetchZoneRecords(ctx context.Context, zoneName string) ([]techDNSRecord, error) {
	var resp struct {
		Records []struct {
			Name     string         `json:"name"`
			Type     string         `json:"type"`
			TTL      int            `json:"ttl"`
			Disabled bool           `json:"disabled"`
			Comments string         `json:"comments"`
			RData    map[string]any `json:"rData"`
		} `json:"records"`
	}
	params := url.Values{
		"domain":   {zoneName},
		"zone":     {zoneName},
		"listZone": {"true"},
	}
	if err := c.do(ctx, http.MethodGet, "/api/zones/records/get", params, &resp); err != nil {
		return nil, err
	}

	records := make([]techDNSRecord, 0, len(resp.Records))
	for _, r := range resp.Records {
		recType := strings.ToUpper(strings.TrimSpace(r.Type))
		// Ignore SOA records (zone authority metadata automatically maintained by Technitium).
		if recType == "SOA" || recType == "" {
			continue
		}
		fqdn := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(r.Name), "."))
		val := extractValueFromTechnitiumRData(recType, r.RData)
		if fqdn == "" || val == "" {
			continue
		}
		ttl := r.TTL
		if ttl <= 0 {
			ttl = 300
		}
		rec := techDNSRecord{
			Zone:     zoneName,
			FQDN:     fqdn,
			Type:     recType,
			Value:    normalizeDNSValue(recType, val),
			TTL:      ttl,
			Comments: strings.TrimSpace(r.Comments),
			Disabled: r.Disabled,
		}
		if id, ok := parseHomaManagedComment(rec.Comments); ok {
			rec.RecordID = id
		}
		records = append(records, rec)
	}
	return records, nil
}

func (c *technitiumClient) addRecord(ctx context.Context, rec techDNSRecord) error {
	params := url.Values{
		"zone":   {rec.Zone},
		"domain": {rec.FQDN},
		"type":   {rec.Type},
		"ttl":    {strconv.Itoa(rec.TTL)},
	}
	if rec.Comments != "" {
		params.Set("comments", rec.Comments)
	}
	if err := applyTechnitiumRDataParams(params, rec.Type, rec.Value, false); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/api/zones/records/add", params, nil)
}

func (c *technitiumClient) updateRecord(ctx context.Context, before, after techDNSRecord) error {
	params := url.Values{
		"zone":    {after.Zone},
		"domain":  {after.FQDN},
		"type":    {after.Type},
		"ttl":     {strconv.Itoa(after.TTL)},
		"disable": {"false"},
	}
	if after.Comments != "" {
		params.Set("comments", after.Comments)
	}
	if err := applyTechnitiumRDataParams(params, before.Type, before.Value, false); err != nil {
		return err
	}
	if err := applyTechnitiumRDataParams(params, after.Type, after.Value, true); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/api/zones/records/update", params, nil)
}

func (c *technitiumClient) deleteRecord(ctx context.Context, rec techDNSRecord) error {
	params := url.Values{
		"zone":   {rec.Zone},
		"domain": {rec.FQDN},
		"type":   {rec.Type},
	}
	if err := applyTechnitiumRDataParams(params, rec.Type, rec.Value, false); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/api/zones/records/delete", params, nil)
}

func extractValueFromTechnitiumRData(recType string, rData map[string]any) string {
	if rData == nil {
		return ""
	}
	switch recType {
	case "A", "AAAA":
		return strings.TrimSpace(stringFromMap(rData, "ipAddress"))
	case "CNAME":
		return strings.TrimSuffix(strings.TrimSpace(stringFromMap(rData, "cname")), ".")
	case "TXT":
		return stringFromMap(rData, "text")
	case "PTR":
		return strings.TrimSuffix(strings.TrimSpace(stringFromMap(rData, "ptrName")), ".")
	case "NS":
		return strings.TrimSuffix(strings.TrimSpace(stringFromMap(rData, "nameServer")), ".")
	case "MX":
		pref, _ := optionalIntConfig(rData, "preference", 10)
		ex := strings.TrimSuffix(strings.TrimSpace(stringFromMap(rData, "exchange")), ".")
		if ex == "" {
			return ""
		}
		return fmt.Sprintf("%d %s", pref, ex)
	case "SRV":
		prio, _ := optionalIntConfig(rData, "priority", 0)
		weight, _ := optionalIntConfig(rData, "weight", 0)
		port, _ := optionalIntConfig(rData, "port", 0)
		target := strings.TrimSuffix(strings.TrimSpace(stringFromMap(rData, "target")), ".")
		if target == "" {
			return ""
		}
		return fmt.Sprintf("%d %d %d %s", prio, weight, port, target)
	case "CAA":
		flags, _ := optionalIntConfig(rData, "flags", 0)
		tag := strings.TrimSpace(stringFromMap(rData, "tag"))
		val := strings.TrimSpace(stringFromMap(rData, "value"))
		if tag == "" || val == "" {
			return ""
		}
		return fmt.Sprintf(`%d %s "%s"`, flags, tag, strings.Trim(val, `"`))
	default:
		b, _ := json.Marshal(rData)
		return string(b)
	}
}

func applyTechnitiumRDataParams(params url.Values, recType, value string, isNew bool) error {
	key := func(base, newKey string) string {
		if isNew {
			return newKey
		}
		return base
	}
	switch recType {
	case "A", "AAAA":
		params.Set(key("ipAddress", "newIpAddress"), value)
	case "CNAME":
		// Technitium CNAME update replaces the record using `cname`.
		params.Set("cname", value)
	case "TXT":
		params.Set(key("text", "newText"), value)
	case "PTR":
		params.Set(key("ptrName", "newPtrName"), value)
	case "NS":
		params.Set(key("nameServer", "newNameServer"), value)
	case "MX":
		parts := strings.Fields(value)
		if len(parts) != 2 {
			return fmt.Errorf("invalid MX record value %q", value)
		}
		params.Set(key("preference", "newPreference"), parts[0])
		params.Set(key("exchange", "newExchange"), strings.TrimSuffix(parts[1], "."))
	case "SRV":
		parts := strings.Fields(value)
		if len(parts) != 4 {
			return fmt.Errorf("invalid SRV record value %q", value)
		}
		params.Set(key("priority", "newPriority"), parts[0])
		params.Set(key("weight", "newWeight"), parts[1])
		params.Set(key("port", "newPort"), parts[2])
		params.Set(key("target", "newTarget"), strings.TrimSuffix(parts[3], "."))
	case "CAA":
		parts := strings.SplitN(strings.TrimSpace(value), " ", 3)
		if len(parts) != 3 {
			return fmt.Errorf("invalid CAA record value %q", value)
		}
		params.Set(key("flags", "newFlags"), parts[0])
		params.Set(key("tag", "newTag"), parts[1])
		params.Set(key("value", "newValue"), strings.Trim(parts[2], `"`))
	default:
		return fmt.Errorf("unsupported DNS record type %q for Technitium", recType)
	}
	return nil
}

func buildMatchedRecordChange(desired, remote techDNSRecord, lastAppliedByID map[string]techDNSRecord) ResourceChange {
	if desired.Value == remote.Value && desired.TTL == remote.TTL && !remote.Disabled {
		return ResourceChange{
			Action:        ActionNoOp,
			ResourceType:  "dns_record",
			ResourceKey:   dnsResourceKey(desired),
			Summary:       fmt.Sprintf("Unchanged %s %s → %s (TTL %ds)", desired.Type, desired.FQDN, desired.Value, desired.TTL),
			Before:        remote.toMap(),
			After:         desired.toMap(),
			ExternalDrift: false,
		}
	}

	externalDrift := remote.Disabled
	if !externalDrift {
		if prev, ok := lastAppliedByID[desired.RecordID]; ok {
			if remote.Value != prev.Value || remote.TTL != prev.TTL {
				externalDrift = true
			}
		} else {
			// Remote already held a conflicting value/TTL prior to Homa managing it.
			externalDrift = true
		}
	}

	var diffDetail string
	switch {
	case remote.Disabled && remote.Value == desired.Value && remote.TTL == desired.TTL:
		diffDetail = fmt.Sprintf("re-enable %s (TTL %ds)", desired.Value, desired.TTL)
	case remote.Value != desired.Value && remote.TTL != desired.TTL:
		diffDetail = fmt.Sprintf("%s (TTL %ds) → %s (TTL %ds)", remote.Value, remote.TTL, desired.Value, desired.TTL)
	case remote.Value != desired.Value:
		diffDetail = fmt.Sprintf("%s → %s", remote.Value, desired.Value)
	default:
		diffDetail = fmt.Sprintf("TTL %ds → %ds", remote.TTL, desired.TTL)
	}

	summary := fmt.Sprintf("Update %s %s (%s)", desired.Type, desired.FQDN, diffDetail)
	if externalDrift {
		summary = fmt.Sprintf("Drift: update %s %s (%s)", desired.Type, desired.FQDN, diffDetail)
	}

	return ResourceChange{
		Action:        ActionUpdate,
		ResourceType:  "dns_record",
		ResourceKey:   dnsResourceKey(desired),
		Summary:       summary,
		Before:        remote.toMap(),
		After:         desired.toMap(),
		ExternalDrift: externalDrift,
	}
}

func formatHomaManagedComment(recordID string) string {
	return homaManagedCommentPrefix + recordID
}

func parseHomaManagedComment(comment string) (string, bool) {
	trimmed := strings.TrimSpace(comment)
	if !strings.HasPrefix(trimmed, homaManagedCommentPrefix) {
		return "", false
	}
	id := strings.TrimSpace(strings.TrimPrefix(trimmed, homaManagedCommentPrefix))
	if id == "" {
		return "", false
	}
	// Stop at whitespace in case an operator appended notes.
	if fields := strings.Fields(id); len(fields) > 0 {
		return fields[0], true
	}
	return id, true
}

func normalizeDNSValue(recType, value string) string {
	trimmed := strings.TrimSpace(value)
	switch recType {
	case "CNAME", "PTR", "NS":
		return strings.ToLower(strings.TrimSuffix(trimmed, "."))
	case "MX":
		parts := strings.Fields(trimmed)
		if len(parts) == 2 {
			return parts[0] + " " + strings.ToLower(strings.TrimSuffix(parts[1], "."))
		}
	case "SRV":
		parts := strings.Fields(trimmed)
		if len(parts) == 4 {
			return parts[0] + " " + parts[1] + " " + parts[2] + " " + strings.ToLower(strings.TrimSuffix(parts[3], "."))
		}
	case "A", "AAAA":
		return strings.ToLower(trimmed)
	}
	return trimmed
}

func dnsResourceKey(r techDNSRecord) string {
	return fmt.Sprintf("%s:%s:%s", r.Zone, r.FQDN, r.Type)
}

func recordNameTypeKey(r techDNSRecord) string {
	return r.Zone + "|" + r.FQDN + "|" + r.Type
}

func recordTupleKey(r techDNSRecord) string {
	return r.Zone + "|" + r.FQDN + "|" + r.Type + "|" + r.Value
}

func sortTechRecords(recs []techDNSRecord) {
	sort.Slice(recs, func(i, j int) bool {
		a, b := recs[i], recs[j]
		if a.Zone != b.Zone {
			return a.Zone < b.Zone
		}
		if a.FQDN != b.FQDN {
			return a.FQDN < b.FQDN
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		if a.Value != b.Value {
			return a.Value < b.Value
		}
		if a.TTL != b.TTL {
			return a.TTL < b.TTL
		}
		return a.RecordID < b.RecordID
	})
}

func sortResourceChanges(changes []ResourceChange) {
	actionRank := func(action string) int {
		switch action {
		case ActionCreate:
			return 0
		case ActionUpdate:
			return 1
		case ActionDelete:
			return 2
		case ActionNoOp:
			return 3
		default:
			return 4
		}
	}
	sort.Slice(changes, func(i, j int) bool {
		a, b := changes[i], changes[j]
		if actionRank(a.Action) != actionRank(b.Action) {
			return actionRank(a.Action) < actionRank(b.Action)
		}
		if a.ResourceKey != b.ResourceKey {
			return a.ResourceKey < b.ResourceKey
		}
		return a.Summary < b.Summary
	})
}

func computeCanonicalChecksum(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func stringFromMap(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func extractStringSlice(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		out := make([]string, len(v))
		copy(out, v)
		return out
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func extractMapSlice(m map[string]any, key string) []map[string]any {
	if m == nil {
		return nil
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []map[string]any:
		return v
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			if elem, ok := item.(map[string]any); ok {
				out = append(out, elem)
			}
		}
		return out
	default:
		return nil
	}
}

func extractStringBoolMap(m map[string]any, key string) map[string]bool {
	out := make(map[string]bool)
	if m == nil {
		return out
	}
	if raw, ok := m[key].(map[string]bool); ok {
		for k, v := range raw {
			out[k] = v
		}
	}
	return out
}

func buildHTTPClient(base *http.Client, timeout time.Duration, skipVerify bool) *http.Client {
	if timeout <= 0 {
		timeout = defaultProviderTimeoutSeconds * time.Second
	}

	var transport http.RoundTripper
	if base != nil && base.Transport != nil {
		if ht, ok := base.Transport.(*http.Transport); ok {
			cloned := ht.Clone()
			if skipVerify {
				if cloned.TLSClientConfig == nil {
					cloned.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
				}
				cloned.TLSClientConfig.InsecureSkipVerify = true // #nosec G402 -- explicit opt-in for homelab self-signed certs
			}
			transport = cloned
		} else {
			transport = base.Transport
		}
	} else {
		cloned := http.DefaultTransport.(*http.Transport).Clone()
		if skipVerify {
			cloned.TLSClientConfig = &tls.Config{
				MinVersion:         tls.VersionTLS12,
				InsecureSkipVerify: true, // #nosec G402 -- explicit opt-in for homelab self-signed certs
			}
		}
		transport = cloned
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

func sanitizeHTTPError(err error, secret string) string {
	var msg string
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		msg = urlErr.Err.Error()
	} else {
		msg = err.Error()
	}
	return redactSecret(msg, secret)
}

func redactSecret(msg, secret string) string {
	if secret == "" {
		return msg
	}
	msg = strings.ReplaceAll(msg, secret, "[redacted]")
	if escaped := url.QueryEscape(secret); escaped != "" && escaped != secret {
		msg = strings.ReplaceAll(msg, escaped, "[redacted]")
	}
	return msg
}
