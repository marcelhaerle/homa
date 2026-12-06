package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/secrets"
	"homa/internal/webhooks"
)

const (
	defaultPageSize = 25
	maxPageSize     = 100
	maxTargetName   = 120
)

// SecretStatus exposes write-only masked credential metadata without ever returning plaintext or ciphertext.
type SecretStatus struct {
	Key         string     `json:"key" doc:"Provider secret key"`
	Configured  bool       `json:"configured" doc:"Whether an encrypted value is stored in SQLite"`
	MaskedValue string     `json:"masked_value,omitempty" doc:"Fixed masked placeholder shown when configured"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty" doc:"UTC timestamp when the secret was last set or rotated"`
}

// Target represents a configured Automation Target with write-only masked credentials.
type Target struct {
	ID                  string         `json:"id" doc:"Unique automation target identifier"`
	Name                string         `json:"name" doc:"Human-readable unique target name"`
	ProviderType        string         `json:"provider_type" doc:"Registered provider type (e.g. technitium_dns, caddy)"`
	ProviderDisplayName string         `json:"provider_display_name" doc:"Human-readable provider name"`
	Category            string         `json:"category" doc:"Provider category (dns, reverse_proxy)"`
	Config              map[string]any `json:"config" doc:"Non-secret provider configuration"`
	Secrets             []SecretStatus `json:"secrets" doc:"Write-only masked credential status entries"`
	Enabled             bool           `json:"enabled" doc:"Whether this target is enabled for Plan & Apply"`
	AutoSync            bool           `json:"auto_sync" doc:"Whether inventory changes trigger automatic Plan & Apply"`
	LastTestStatus      string         `json:"last_test_status" doc:"Outcome of most recent connectivity test (untested, ok, error)"`
	LastTestMessage     string         `json:"last_test_message" doc:"Message from most recent connectivity test"`
	LastTestedAt        *time.Time     `json:"last_tested_at,omitempty" doc:"UTC timestamp of most recent connectivity test"`
	LastSyncStatus      string         `json:"last_sync_status" doc:"Outcome of most recent sync/apply (never, ok, error, drift)"`
	LastSyncedAt        *time.Time     `json:"last_synced_at,omitempty" doc:"UTC timestamp of most recent sync/apply"`
	Notes               string         `json:"notes" doc:"Optional operator Markdown notes"`
	CreatedAt           time.Time      `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt           time.Time      `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// TargetListResult represents a paginated, filtered, sorted list of Automation Targets.
type TargetListResult struct {
	Items      []Target `json:"items" doc:"Automation targets on the requested page"`
	Total      int      `json:"total" doc:"Total matching automation targets across all pages"`
	Page       int      `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int      `json:"page_size" doc:"Number of items per page"`
	TotalPages int      `json:"total_pages" doc:"Total number of available pages"`
}

// ProvidersResponse describes available compiled-in providers and secrets vault readiness.
type ProvidersResponse struct {
	VaultConfigured bool                 `json:"vault_configured" doc:"Whether HOMA_MASTER_KEY is configured and valid for encrypting secrets"`
	VaultError      string               `json:"vault_error,omitempty" doc:"Actionable guidance when the secrets vault is not ready"`
	Providers       []ProviderDescriptor `json:"providers" doc:"Compiled-in automation providers"`
}

// ListTargetsInput captures filter, sort, and pagination parameters for listing automation targets.
type ListTargetsInput struct {
	Search       string
	ProviderType string
	Enabled      *bool
	AutoSync     *bool
	SortBy       string
	SortDir      string
	Page         int
	PageSize     int
}

// CreateTargetInput captures fields required to create an automation target.
type CreateTargetInput struct {
	Name         string
	ProviderType string
	Config       map[string]any
	Secrets      map[string]string
	Enabled      *bool
	AutoSync     *bool
	Notes        string
}

// UpdateTargetInput captures partial update fields for an existing automation target.
type UpdateTargetInput struct {
	Name         *string
	Config       map[string]any
	ReplaceCfg   bool
	Secrets      map[string]string
	ClearSecrets []string
	Enabled      *bool
	AutoSync     *bool
	Notes        *string
}

// Service manages Automation Targets, AES-256-GCM secret persistence, provider registry operations,
// and the Plan & Apply + Auto-Sync execution engine.
type Service struct {
	repo     db.AutomationRepository
	vault    *secrets.Vault
	registry *Registry

	inv    *inventory.Service
	runner *jobs.Runner

	autoSyncMu      sync.Mutex
	pendingAutoSync map[string]string

	eventHookMu      sync.RWMutex
	eventHook        func(webhooks.Event)
	entityDeleteHook func(ctx context.Context, entityType, entityID string)
}

// SetEntityDeleteHook registers a callback invoked after an Automation Target is deleted.
func (s *Service) SetEntityDeleteHook(fn func(ctx context.Context, entityType, entityID string)) {
	s.eventHookMu.Lock()
	defer s.eventHookMu.Unlock()
	s.entityDeleteHook = fn
}

func (s *Service) notifyEntityDeleted(ctx context.Context, entityID string) {
	s.eventHookMu.RLock()
	fn := s.entityDeleteHook
	s.eventHookMu.RUnlock()
	if fn != nil {
		fn(ctx, string(inventory.EntityTypeAutomationTarget), entityID)
	}
}

// SetEventHook registers a non-blocking notification emitter for automation lifecycle events.
func (s *Service) SetEventHook(fn func(webhooks.Event)) {
	s.eventHookMu.Lock()
	defer s.eventHookMu.Unlock()
	s.eventHook = fn
}

func (s *Service) emitWebhookEvent(ev webhooks.Event) {
	s.eventHookMu.RLock()
	fn := s.eventHook
	s.eventHookMu.RUnlock()
	if fn != nil {
		fn(ev)
	}
}

// NewService constructs an automation domain service.
func NewService(repo db.AutomationRepository, vault *secrets.Vault, registry *Registry) *Service {
	if registry == nil {
		registry = DefaultRegistry(nil)
	}
	return &Service{
		repo:            repo,
		vault:           vault,
		registry:        registry,
		pendingAutoSync: make(map[string]string),
	}
}

// Providers returns the compiled-in automation provider descriptors and vault readiness status.
func (s *Service) Providers() ProvidersResponse {
	resp := ProvidersResponse{
		VaultConfigured: s.vault != nil && s.vault.Configured(),
		Providers:       s.registry.List(),
	}
	if !resp.VaultConfigured {
		if s.vault == nil {
			resp.VaultError = secrets.ErrMasterKeyNotConfigured.Error()
		} else if err := s.vault.Err(); err != nil {
			resp.VaultError = err.Error()
		}
	}
	return resp
}

// ListTargets returns a filtered, sorted, paginated list of automation targets with masked secrets.
func (s *Service) ListTargets(ctx context.Context, in ListTargetsInput) (TargetListResult, error) {
	rows, err := s.repo.ListAllTargets(ctx)
	if err != nil {
		return TargetListResult{}, err
	}
	secretMetaByTarget, err := s.repo.ListAllTargetSecretMetadata(ctx)
	if err != nil {
		return TargetListResult{}, err
	}

	search := strings.ToLower(strings.TrimSpace(in.Search))
	providerFilter := strings.TrimSpace(in.ProviderType)

	filtered := make([]Target, 0, len(rows))
	for _, row := range rows {
		if providerFilter != "" && row.ProviderType != providerFilter {
			continue
		}
		if in.Enabled != nil && row.Enabled != *in.Enabled {
			continue
		}
		if in.AutoSync != nil && row.AutoSync != *in.AutoSync {
			continue
		}

		target, buildErr := s.buildTargetView(row, secretMetaByTarget[row.ID])
		if buildErr != nil {
			return TargetListResult{}, buildErr
		}

		if search != "" && !matchesTargetSearch(target, search) {
			continue
		}
		filtered = append(filtered, target)
	}

	sortTargets(filtered, in.SortBy, in.SortDir)

	page := in.Page
	if page < 1 {
		page = 1
	}
	pageSize := in.PageSize
	if pageSize < 1 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}

	total := len(filtered)
	totalPages := 0
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}

	start := (page - 1) * pageSize
	if start >= total {
		return TargetListResult{
			Items:      []Target{},
			Total:      total,
			Page:       page,
			PageSize:   pageSize,
			TotalPages: totalPages,
		}, nil
	}
	end := min(start+pageSize, total)

	return TargetListResult{
		Items:      filtered[start:end],
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

// GetTarget retrieves a single automation target with masked secret statuses.
func (s *Service) GetTarget(ctx context.Context, id string) (Target, error) {
	row, err := s.repo.GetTargetByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Target{}, ErrNotFound
		}
		return Target{}, err
	}
	secRows, err := s.repo.ListTargetSecrets(ctx, id)
	if err != nil {
		return Target{}, err
	}
	return s.buildTargetView(row, secretRecordsToMetadata(secRows))
}

// CreateTarget validates configuration, encrypts secrets with AES-256-GCM, and persists a new target.
func (s *Service) CreateTarget(ctx context.Context, in CreateTargetInput) (Target, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Target{}, fmt.Errorf("%w: target name is required", ErrValidation)
	}
	if len(name) > maxTargetName {
		return Target{}, fmt.Errorf("%w: target name must be at most %d characters", ErrValidation, maxTargetName)
	}

	providerType := strings.TrimSpace(in.ProviderType)
	provider, ok := s.registry.Get(providerType)
	if !ok {
		return Target{}, fmt.Errorf("%w: unsupported automation provider %q", ErrValidation, providerType)
	}
	desc := provider.Descriptor()

	cfg := normalizeConfigMap(in.Config)
	if err := validateAllowedConfigKeys(desc, cfg); err != nil {
		return Target{}, err
	}

	allowedSecrets := activeSecretKeySet(desc, cfg)
	nonEmptySecrets := make(map[string]string)
	configuredSecrets := make(map[string]bool)
	for k, v := range in.Secrets {
		if !allowedSecrets[k] {
			return Target{}, fmt.Errorf("%w: unknown or inactive secret key %q for provider %s", ErrValidation, k, providerType)
		}
		if strings.TrimSpace(v) != "" {
			nonEmptySecrets[k] = v
			configuredSecrets[k] = true
		}
	}

	if err := provider.ValidateConfig(cfg, configuredSecrets); err != nil {
		return Target{}, err
	}

	targetID := uuid.NewString()
	now := time.Now().UTC()

	encryptedSecrets, err := s.encryptSecretsMap(targetID, nonEmptySecrets, now)
	if err != nil {
		return Target{}, err
	}

	configJSON, err := json.Marshal(cfg)
	if err != nil {
		return Target{}, fmt.Errorf("marshal target config: %w", err)
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	autoSync := false
	if in.AutoSync != nil {
		autoSync = *in.AutoSync
	}

	rec := db.AutomationTargetRecord{
		ID:              targetID,
		Name:            name,
		ProviderType:    providerType,
		ConfigJSON:      string(configJSON),
		Enabled:         enabled,
		AutoSync:        autoSync,
		LastTestStatus:  TestStatusUntested,
		LastTestMessage: "",
		LastSyncStatus:  SyncStatusNever,
		Notes:           in.Notes,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	created, err := s.repo.CreateTarget(ctx, rec, encryptedSecrets)
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			return Target{}, fmt.Errorf("%w: an automation target named %q already exists", ErrConflict, name)
		}
		return Target{}, err
	}

	return s.buildTargetView(created, secretRecordsToMetadata(encryptedSecrets))
}

// UpdateTarget partially updates an existing target while preserving untouched encrypted secrets,
// encrypting any explicitly rotated secrets, and deleting any explicitly cleared or mode-orphaned secrets.
func (s *Service) UpdateTarget(ctx context.Context, id string, in UpdateTargetInput) (Target, error) {
	existing, err := s.repo.GetTargetByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Target{}, ErrNotFound
		}
		return Target{}, err
	}

	provider, ok := s.registry.Get(existing.ProviderType)
	if !ok {
		return Target{}, fmt.Errorf("%w: unsupported automation provider %q", ErrValidation, existing.ProviderType)
	}
	desc := provider.Descriptor()

	existingSecrets, err := s.repo.ListTargetSecrets(ctx, id)
	if err != nil {
		return Target{}, err
	}

	name := existing.Name
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return Target{}, fmt.Errorf("%w: target name cannot be empty", ErrValidation)
		}
		if len(trimmed) > maxTargetName {
			return Target{}, fmt.Errorf("%w: target name must be at most %d characters", ErrValidation, maxTargetName)
		}
		name = trimmed
	}

	cfg := decodeConfigJSON(existing.ConfigJSON)
	if in.ReplaceCfg {
		cfg = normalizeConfigMap(in.Config)
	}
	if err := validateAllowedConfigKeys(desc, cfg); err != nil {
		return Target{}, err
	}

	allProviderSecrets := allowedSecretKeys(desc)
	activeSecrets := activeSecretKeySet(desc, cfg)

	clearSet := make(map[string]struct{}, len(in.ClearSecrets))
	deleteKeys := make([]string, 0, len(in.ClearSecrets))
	addDeleteKey := func(k string) {
		if _, dup := clearSet[k]; !dup {
			clearSet[k] = struct{}{}
			deleteKeys = append(deleteKeys, k)
		}
	}

	configuredSecrets := make(map[string]bool, len(existingSecrets))
	for _, sec := range existingSecrets {
		if !activeSecrets[sec.SecretKey] {
			// Automatically purge secrets orphaned by a delivery_mode change.
			addDeleteKey(sec.SecretKey)
			continue
		}
		configuredSecrets[sec.SecretKey] = true
	}

	for _, k := range in.ClearSecrets {
		if !allProviderSecrets[k] {
			return Target{}, fmt.Errorf("%w: unknown secret key %q in clear_secrets", ErrValidation, k)
		}
		addDeleteKey(k)
		delete(configuredSecrets, k)
	}

	toEncrypt := make(map[string]string)
	for k, v := range in.Secrets {
		if !activeSecrets[k] {
			return Target{}, fmt.Errorf("%w: unknown or inactive secret key %q for provider %s", ErrValidation, k, existing.ProviderType)
		}
		if strings.TrimSpace(v) == "" {
			// Blank/omitted secret fields preserve existing stored credentials.
			continue
		}
		if _, clearing := clearSet[k]; clearing {
			return Target{}, fmt.Errorf("%w: secret %q cannot be both rotated and cleared in the same request", ErrValidation, k)
		}
		toEncrypt[k] = v
		configuredSecrets[k] = true
	}

	if err := provider.ValidateConfig(cfg, configuredSecrets); err != nil {
		return Target{}, err
	}

	now := time.Now().UTC()
	upsertSecrets, err := s.encryptSecretsMap(id, toEncrypt, now)
	if err != nil {
		return Target{}, err
	}

	configJSON, err := json.Marshal(cfg)
	if err != nil {
		return Target{}, fmt.Errorf("marshal target config: %w", err)
	}

	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	autoSync := existing.AutoSync
	if in.AutoSync != nil {
		autoSync = *in.AutoSync
	}
	notes := existing.Notes
	if in.Notes != nil {
		notes = *in.Notes
	}

	updatedRec := existing
	updatedRec.Name = name
	updatedRec.ConfigJSON = string(configJSON)
	updatedRec.Enabled = enabled
	updatedRec.AutoSync = autoSync
	updatedRec.Notes = notes
	updatedRec.UpdatedAt = now

	saved, err := s.repo.UpdateTarget(ctx, updatedRec, upsertSecrets, deleteKeys)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Target{}, ErrNotFound
		}
		if errors.Is(err, db.ErrConflict) {
			return Target{}, fmt.Errorf("%w: an automation target named %q already exists", ErrConflict, name)
		}
		return Target{}, err
	}

	secAfter, err := s.repo.ListTargetSecrets(ctx, id)
	if err != nil {
		return Target{}, err
	}
	return s.buildTargetView(saved, secretRecordsToMetadata(secAfter))
}

// DeleteTarget permanently deletes an automation target and cascades its encrypted secrets.
func (s *Service) DeleteTarget(ctx context.Context, id string) error {
	deleted, err := s.repo.DeleteTarget(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	s.notifyEntityDeleted(ctx, id)
	return nil
}

// TestConnection decrypts stored credentials in memory, runs the provider's read-only connectivity check,
// persists the resulting status/message/timestamp on the target, and returns the check result.
func (s *Service) TestConnection(ctx context.Context, id string) (ConnectionTestResult, error) {
	rec, err := s.repo.GetTargetByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ConnectionTestResult{}, ErrNotFound
		}
		return ConnectionTestResult{}, err
	}

	provider, ok := s.registry.Get(rec.ProviderType)
	if !ok {
		return ConnectionTestResult{}, fmt.Errorf("%w: unsupported automation provider %q", ErrValidation, rec.ProviderType)
	}

	secRows, err := s.repo.ListTargetSecrets(ctx, id)
	if err != nil {
		return ConnectionTestResult{}, err
	}

	decrypted := make(map[string]string, len(secRows))
	if len(secRows) > 0 {
		if err := s.requireVault(); err != nil {
			return ConnectionTestResult{}, err
		}
		for _, sec := range secRows {
			plain, decErr := s.vault.Decrypt(sec.Ciphertext, secretAAD(id, sec.SecretKey))
			if decErr != nil {
				return ConnectionTestResult{}, fmt.Errorf("%w: %w", ErrVaultUnavailable, decErr)
			}
			decrypted[sec.SecretKey] = plain
		}
	}

	runtimeTarget := TargetRuntime{
		ID:           rec.ID,
		Name:         rec.Name,
		ProviderType: rec.ProviderType,
		Config:       decodeConfigJSON(rec.ConfigJSON),
		Secrets:      decrypted,
	}

	result, err := provider.TestConnection(ctx, runtimeTarget)
	if err != nil {
		return ConnectionTestResult{}, err
	}

	status := TestStatusError
	if result.OK {
		status = TestStatusOK
	}
	checkedAt := result.CheckedAt
	if checkedAt.IsZero() {
		checkedAt = time.Now().UTC()
		result.CheckedAt = checkedAt
	}

	if _, updateErr := s.repo.UpdateTargetTestStatus(ctx, rec.ID, status, result.Message, checkedAt); updateErr != nil {
		return ConnectionTestResult{}, updateErr
	}
	return result, nil
}

func (s *Service) requireVault() error {
	if s.vault.Configured() {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrVaultUnavailable, s.vault.Err())
}

func (s *Service) encryptSecretsMap(targetID string, plain map[string]string, now time.Time) ([]db.TargetSecretRecord, error) {
	if len(plain) == 0 {
		return nil, nil
	}
	if err := s.requireVault(); err != nil {
		return nil, err
	}

	keys := make([]string, 0, len(plain))
	for k := range plain {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	encrypted := make([]db.TargetSecretRecord, 0, len(keys))
	for _, k := range keys {
		ct, err := s.vault.Encrypt(plain[k], secretAAD(targetID, k))
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrVaultUnavailable, err)
		}
		encrypted = append(encrypted, db.TargetSecretRecord{
			TargetID:   targetID,
			SecretKey:  k,
			Ciphertext: ct,
			UpdatedAt:  now,
		})
	}
	return encrypted, nil
}

func (s *Service) buildTargetView(row db.AutomationTargetRecord, secretMeta []db.TargetSecretMetadata) (Target, error) {
	cfg := decodeConfigJSON(row.ConfigJSON)

	metaByKey := make(map[string]db.TargetSecretMetadata, len(secretMeta))
	for _, m := range secretMeta {
		metaByKey[m.SecretKey] = m
	}

	displayName := row.ProviderType
	category := ""
	secretStatuses := make([]SecretStatus, 0)

	if provider, ok := s.registry.Get(row.ProviderType); ok {
		desc := provider.Descriptor()
		displayName = desc.DisplayName
		category = desc.Category

		for _, sf := range activeSecretFields(desc, cfg) {
			if m, configured := metaByKey[sf.Key]; configured {
				ts := m.UpdatedAt
				secretStatuses = append(secretStatuses, SecretStatus{
					Key:         sf.Key,
					Configured:  true,
					MaskedValue: MaskedSecretPlaceholder,
					UpdatedAt:   &ts,
				})
			} else {
				secretStatuses = append(secretStatuses, SecretStatus{
					Key:        sf.Key,
					Configured: false,
				})
			}
		}
	} else {
		for _, m := range secretMeta {
			ts := m.UpdatedAt
			secretStatuses = append(secretStatuses, SecretStatus{
				Key:         m.SecretKey,
				Configured:  true,
				MaskedValue: MaskedSecretPlaceholder,
				UpdatedAt:   &ts,
			})
		}
	}

	return Target{
		ID:                  row.ID,
		Name:                row.Name,
		ProviderType:        row.ProviderType,
		ProviderDisplayName: displayName,
		Category:            category,
		Config:              cfg,
		Secrets:             secretStatuses,
		Enabled:             row.Enabled,
		AutoSync:            row.AutoSync,
		LastTestStatus:      row.LastTestStatus,
		LastTestMessage:     row.LastTestMessage,
		LastTestedAt:        row.LastTestedAt,
		LastSyncStatus:      row.LastSyncStatus,
		LastSyncedAt:        row.LastSyncedAt,
		Notes:               row.Notes,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}, nil
}

func secretRecordsToMetadata(rows []db.TargetSecretRecord) []db.TargetSecretMetadata {
	meta := make([]db.TargetSecretMetadata, 0, len(rows))
	for _, sec := range rows {
		meta = append(meta, db.TargetSecretMetadata{
			TargetID:  sec.TargetID,
			SecretKey: sec.SecretKey,
			UpdatedAt: sec.UpdatedAt,
		})
	}
	return meta
}

func activeSecretFields(desc ProviderDescriptor, cfg map[string]any) []SecretFieldSchema {
	deliveryMode, _ := optionalStringConfig(cfg, "delivery_mode")
	out := make([]SecretFieldSchema, 0, len(desc.SecretFields))
	for _, sf := range desc.SecretFields {
		if sf.DeliveryMode == "" || sf.DeliveryMode == deliveryMode {
			out = append(out, sf)
		}
	}
	return out
}

func activeSecretKeySet(desc ProviderDescriptor, cfg map[string]any) map[string]bool {
	fields := activeSecretFields(desc, cfg)
	allowed := make(map[string]bool, len(fields))
	for _, sf := range fields {
		allowed[sf.Key] = true
	}
	return allowed
}

func secretAAD(targetID, secretKey string) string {
	return "target:" + targetID + ":secret:" + secretKey
}

func normalizeConfigMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	maps.Copy(out, in)
	return out
}

func decodeConfigJSON(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func validateAllowedConfigKeys(desc ProviderDescriptor, cfg map[string]any) error {
	allowed := make(map[string]bool, len(desc.ConfigFields))
	for _, f := range desc.ConfigFields {
		allowed[f.Key] = true
	}
	for k := range cfg {
		if !allowed[k] {
			return fmt.Errorf("%w: unknown config key %q for provider %s", ErrValidation, k, desc.Type)
		}
	}
	return nil
}

func allowedSecretKeys(desc ProviderDescriptor) map[string]bool {
	allowed := make(map[string]bool, len(desc.SecretFields))
	for _, f := range desc.SecretFields {
		allowed[f.Key] = true
	}
	return allowed
}

func matchesTargetSearch(t Target, query string) bool {
	if strings.Contains(strings.ToLower(t.Name), query) ||
		strings.Contains(strings.ToLower(t.ProviderType), query) ||
		strings.Contains(strings.ToLower(t.ProviderDisplayName), query) ||
		strings.Contains(strings.ToLower(t.Notes), query) ||
		strings.Contains(strings.ToLower(t.LastTestMessage), query) {
		return true
	}
	for _, v := range t.Config {
		if s, ok := v.(string); ok && strings.Contains(strings.ToLower(s), query) {
			return true
		}
	}
	return false
}

func sortTargets(items []Target, sortBy, sortDir string) {
	desc := strings.EqualFold(sortDir, "desc")
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		var cmp int
		switch sortBy {
		case "provider_type":
			cmp = strings.Compare(strings.ToLower(a.ProviderType), strings.ToLower(b.ProviderType))
		case "enabled":
			cmp = compareBool(a.Enabled, b.Enabled)
		case "auto_sync":
			cmp = compareBool(a.AutoSync, b.AutoSync)
		case "last_test_status":
			cmp = strings.Compare(strings.ToLower(a.LastTestStatus), strings.ToLower(b.LastTestStatus))
		case "updated_at":
			cmp = a.UpdatedAt.Compare(b.UpdatedAt)
		default:
			cmp = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if cmp == 0 {
			cmp = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if cmp == 0 {
			cmp = strings.Compare(a.ID, b.ID)
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

func compareBool(a, b bool) int {
	if a == b {
		return 0
	}
	if !a && b {
		return -1
	}
	return 1
}
