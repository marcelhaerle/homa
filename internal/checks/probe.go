package checks

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxHTTPBodyReadBytes = 1 << 20 // 1 MiB

type httpHeaderKV struct {
	Name  string
	Value string
}

type resolvedHTTPCredentials struct {
	AuthHeader        string
	BasicAuthSet      bool
	BasicAuthUsername string
	BasicAuthPassword string
	Headers           []httpHeaderKV
}

type probeOutcome struct {
	Connected         bool
	Reachable         bool
	StatusCode        *int
	Body              string
	DNSAnswers        []string
	CertDaysRemaining *int64
	ResponseTimeMS    int64
	ErrorMessage      string
}

func executeProbe(ctx context.Context, client *http.Client, prober NetProber, now time.Time, check Check, creds resolvedHTTPCredentials) probeOutcome {
	switch check.Type {
	case CheckTypeHTTP:
		return executeHTTPProbe(ctx, client, check, creds)
	case CheckTypeTCP:
		return executeTCPProbe(ctx, check)
	case CheckTypeDNS:
		return executeDNSProbe(ctx, prober, check)
	case CheckTypeICMP:
		return executeICMPProbe(ctx, prober, check)
	case CheckTypeTLS:
		return executeTLSProbe(ctx, now, check)
	default:
		return probeOutcome{
			ErrorMessage: fmt.Sprintf("unsupported check type %q", check.Type),
		}
	}
}

func executeHTTPProbe(ctx context.Context, client *http.Client, check Check, creds resolvedHTTPCredentials) probeOutcome {
	method := check.HTTPMethod
	if method == "" {
		method = http.MethodGet
	}

	req, err := http.NewRequestWithContext(ctx, method, check.Target, nil)
	if err != nil {
		return probeOutcome{ErrorMessage: fmt.Sprintf("build request: %v", err)}
	}
	req.Header.Set("User-Agent", "Homa-Check/1.0")
	for _, h := range creds.Headers {
		req.Header.Set(h.Name, h.Value)
	}
	if creds.BasicAuthSet {
		req.SetBasicAuth(creds.BasicAuthUsername, creds.BasicAuthPassword)
	}
	if creds.AuthHeader != "" {
		req.Header.Set("Authorization", creds.AuthHeader)
	}

	httpClient := client
	if !check.VerifyTLS && isHTTPSTarget(check.Target) {
		var closeTransport func()
		httpClient, closeTransport = insecureHTTPSClient(client)
		if closeTransport != nil {
			defer closeTransport()
		}
	}

	start := time.Now()
	resp, err := httpClient.Do(req)
	elapsedMS := time.Since(start).Milliseconds()
	if err != nil {
		return probeOutcome{
			ResponseTimeMS: elapsedMS,
			ErrorMessage:   err.Error(),
		}
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBodyReadBytes))
	elapsedMS = time.Since(start).Milliseconds()
	if readErr != nil {
		code := resp.StatusCode
		return probeOutcome{
			Connected:      true,
			StatusCode:     &code,
			ResponseTimeMS: elapsedMS,
			ErrorMessage:   fmt.Sprintf("read response body: %v", readErr),
		}
	}

	code := resp.StatusCode
	return probeOutcome{
		Connected:      true,
		StatusCode:     &code,
		Body:           string(bodyBytes),
		ResponseTimeMS: elapsedMS,
	}
}

func isHTTPSTarget(target string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(target)), "https://")
}

func insecureHTTPSClient(base *http.Client) (*http.Client, func()) {
	var transport *http.Transport
	if base != nil && base.Transport != nil {
		if ht, ok := base.Transport.(*http.Transport); ok {
			transport = ht.Clone()
		} else {
			return base, nil
		}
	} else {
		transport = http.DefaultTransport.(*http.Transport).Clone()
	}

	var tlsCfg *tls.Config
	if transport.TLSClientConfig != nil {
		tlsCfg = transport.TLSClientConfig.Clone()
	} else {
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if tlsCfg.MinVersion < tls.VersionTLS12 {
		tlsCfg.MinVersion = tls.VersionTLS12
	}
	tlsCfg.InsecureSkipVerify = true // #nosec G402 -- explicit per-Check opt-in for homelab self-signed certs //nolint:gosec
	transport.TLSClientConfig = tlsCfg

	clonedClient := &http.Client{
		Transport: transport,
	}
	if base != nil {
		clonedClient.CheckRedirect = base.CheckRedirect
		clonedClient.Jar = base.Jar
		clonedClient.Timeout = base.Timeout
	}
	return clonedClient, transport.CloseIdleConnections
}

func executeTCPProbe(ctx context.Context, check Check) probeOutcome {
	var dialer net.Dialer
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", check.Target)
	elapsedMS := time.Since(start).Milliseconds()
	if err != nil {
		return probeOutcome{
			Connected:      false,
			ResponseTimeMS: elapsedMS,
			ErrorMessage:   err.Error(),
		}
	}
	_ = conn.Close()
	return probeOutcome{
		Connected:      true,
		ResponseTimeMS: elapsedMS,
	}
}

func executeDNSProbe(ctx context.Context, prober NetProber, check Check) probeOutcome {
	if prober == nil {
		prober = NewRealNetProber()
	}
	res, err := prober.LookupDNS(ctx, check.Target, check.DNSRecordType, check.DNSResolver)
	if err != nil {
		return probeOutcome{
			ResponseTimeMS: res.ResponseTimeMS,
			ErrorMessage:   err.Error(),
		}
	}
	return probeOutcome{
		Connected:      len(res.Answers) > 0,
		DNSAnswers:     res.Answers,
		ResponseTimeMS: res.ResponseTimeMS,
	}
}

func executeICMPProbe(ctx context.Context, prober NetProber, check Check) probeOutcome {
	if prober == nil {
		prober = NewRealNetProber()
	}
	res, err := prober.PingICMP(ctx, check.Target)
	if err != nil {
		return probeOutcome{
			Reachable:      false,
			ResponseTimeMS: res.ResponseTimeMS,
			ErrorMessage:   err.Error(),
		}
	}
	return probeOutcome{
		Reachable:      res.Reachable,
		ResponseTimeMS: res.ResponseTimeMS,
	}
}

func executeTLSProbe(ctx context.Context, now time.Time, check Check) probeOutcome {
	host, _, err := net.SplitHostPort(check.Target)
	if err != nil {
		return probeOutcome{ErrorMessage: fmt.Sprintf("invalid TLS target %q: %v", check.Target, err)}
	}
	var dialer net.Dialer
	start := time.Now()
	rawConn, err := dialer.DialContext(ctx, "tcp", check.Target)
	if err != nil {
		return probeOutcome{
			Connected:      false,
			ResponseTimeMS: time.Since(start).Milliseconds(),
			ErrorMessage:   err.Error(),
		}
	}
	defer func() {
		_ = rawConn.Close()
	}()

	cfg := &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // Must inspect self-signed/internal homelab TLS certificates to measure expiry.
	}
	if net.ParseIP(host) == nil {
		cfg.ServerName = host
	}
	tlsConn := tls.Client(rawConn, cfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return probeOutcome{
			Connected:      false,
			ResponseTimeMS: time.Since(start).Milliseconds(),
			ErrorMessage:   fmt.Sprintf("TLS handshake failed: %v", err),
		}
	}
	elapsedMS := time.Since(start).Milliseconds()

	state := tlsConn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return probeOutcome{
			Connected:      true,
			ResponseTimeMS: elapsedMS,
			ErrorMessage:   "peer presented no TLS certificates",
		}
	}
	leaf := state.PeerCertificates[0]
	days := int64(math.Floor(leaf.NotAfter.UTC().Sub(now.UTC()).Hours() / 24))
	return probeOutcome{
		Connected:         true,
		CertDaysRemaining: &days,
		ResponseTimeMS:    elapsedMS,
	}
}

func evaluateConditions(checkType CheckType, conditions []Condition, outcome probeOutcome) (bool, []ConditionResult) {
	results := make([]ConditionResult, 0, len(conditions))
	allPassed := outcome.ErrorMessage == ""

	for _, cond := range conditions {
		res := evaluateSingleCondition(checkType, cond, outcome)
		if !res.Passed {
			allPassed = false
		}
		results = append(results, res)
	}
	return allPassed, results
}

func evaluateSingleCondition(checkType CheckType, cond Condition, outcome probeOutcome) ConditionResult {
	res := ConditionResult{
		Field:    cond.Field,
		Operator: cond.Operator,
		Expected: cond.Value,
	}

	if outcome.ErrorMessage != "" {
		res.Observed = "error"
		res.Passed = false
		return res
	}

	if cond.Field == "response_time_ms" {
		res.Observed = strconv.FormatInt(outcome.ResponseTimeMS, 10)
		res.Passed = matchInt64(outcome.ResponseTimeMS, cond.Operator, cond.Value)
		return res
	}

	switch checkType {
	case CheckTypeHTTP:
		switch cond.Field {
		case "status":
			if outcome.StatusCode == nil {
				res.Observed = ""
				res.Passed = false
				return res
			}
			code := *outcome.StatusCode
			res.Observed = strconv.Itoa(code)
			res.Passed = matchStatus(code, cond.Operator, cond.Value)
			return res
		case "body":
			contains := strings.Contains(outcome.Body, cond.Value)
			switch cond.Operator {
			case "contains":
				res.Passed = contains
				if contains {
					res.Observed = "matched"
				} else {
					res.Observed = "not found"
				}
			case "not_contains":
				res.Passed = !contains
				if !contains {
					res.Observed = "not found"
				} else {
					res.Observed = "matched"
				}
			}
			return res
		}
	case CheckTypeTCP:
		if cond.Field == "connected" {
			res.Observed = strconv.FormatBool(outcome.Connected)
			res.Passed = outcome.Connected && strings.ToLower(cond.Value) == "true"
			return res
		}
	case CheckTypeDNS:
		switch cond.Field {
		case "resolved":
			resolved := len(outcome.DNSAnswers) > 0
			res.Observed = strconv.FormatBool(resolved)
			res.Passed = resolved && strings.ToLower(cond.Value) == "true"
			return res
		case "answer":
			if len(outcome.DNSAnswers) == 0 {
				res.Observed = "(empty)"
			} else {
				res.Observed = strings.Join(outcome.DNSAnswers, ", ")
			}
			res.Passed = matchDNSAnswer(outcome.DNSAnswers, cond.Operator, cond.Value)
			return res
		}
	case CheckTypeICMP:
		if cond.Field == "reachable" {
			res.Observed = strconv.FormatBool(outcome.Reachable)
			res.Passed = outcome.Reachable && strings.ToLower(cond.Value) == "true"
			return res
		}
	case CheckTypeTLS:
		if cond.Field == "cert_days_remaining" {
			if outcome.CertDaysRemaining == nil {
				res.Observed = ""
				res.Passed = false
				return res
			}
			days := *outcome.CertDaysRemaining
			res.Observed = strconv.FormatInt(days, 10)
			res.Passed = matchInt64(days, cond.Operator, cond.Value)
			return res
		}
	}

	res.Observed = "unsupported"
	res.Passed = false
	return res
}

func matchStatus(code int, op, expected string) bool {
	if isStatusClass(expected) {
		classDigit := int(expected[0] - '0')
		inClass := code/100 == classDigit
		switch op {
		case "eq":
			return inClass
		case "ne":
			return !inClass
		default:
			return false
		}
	}
	target, err := strconv.Atoi(expected)
	if err != nil {
		return false
	}
	switch op {
	case "eq":
		return code == target
	case "ne":
		return code != target
	case "lt":
		return code < target
	case "lte":
		return code <= target
	case "gt":
		return code > target
	case "gte":
		return code >= target
	default:
		return false
	}
}

func matchDNSAnswer(answers []string, op, expected string) bool {
	want := strings.TrimSuffix(strings.TrimSpace(expected), ".")
	switch op {
	case "eq":
		for _, a := range answers {
			if strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(a), "."), want) {
				return true
			}
		}
		return false
	case "ne":
		if len(answers) == 0 {
			return false
		}
		for _, a := range answers {
			if strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(a), "."), want) {
				return false
			}
		}
		return true
	case "contains":
		wantLower := strings.ToLower(want)
		for _, a := range answers {
			if strings.Contains(strings.ToLower(a), wantLower) {
				return true
			}
		}
		return false
	case "not_contains":
		if len(answers) == 0 {
			return false
		}
		wantLower := strings.ToLower(want)
		for _, a := range answers {
			if strings.Contains(strings.ToLower(a), wantLower) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func matchInt64(observed int64, op, expected string) bool {
	target, err := strconv.ParseInt(expected, 10, 64)
	if err != nil {
		return false
	}
	switch op {
	case "eq":
		return observed == target
	case "ne":
		return observed != target
	case "lt":
		return observed < target
	case "lte":
		return observed <= target
	case "gt":
		return observed > target
	case "gte":
		return observed >= target
	default:
		return false
	}
}
