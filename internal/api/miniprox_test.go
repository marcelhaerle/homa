package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"homa/internal/automation"
)

func TestMiniproxProviderRegistrationAndValidation(t *testing.T) {
	t.Parallel()

	env := newAutomationTestEnv(t, generateTestHexKey(t))

	provRec := getRequest(t, env.handler, "/api/v1/automation/providers", "", env.cookie)
	if provRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/automation/providers: expected 200, got %d: %s", provRec.Code, provRec.Body.String())
	}

	var provResp automation.ProvidersResponse
	if err := json.Unmarshal(provRec.Body.Bytes(), &provResp); err != nil {
		t.Fatalf("decode providers response: %v", err)
	}

	var miniproxDesc *automation.ProviderDescriptor
	for i := range provResp.Providers {
		if provResp.Providers[i].Type == automation.ProviderTypeMiniprox {
			miniproxDesc = &provResp.Providers[i]
			break
		}
	}
	if miniproxDesc == nil {
		t.Fatalf("expected miniprox provider in registry, got %+v", provResp.Providers)
	}
	if miniproxDesc.DisplayName != "miniprox Reverse Proxy" {
		t.Fatalf("unexpected display name: %q", miniproxDesc.DisplayName)
	}
	if miniproxDesc.Category != automation.CategoryReverseProxy {
		t.Fatalf("unexpected category: %q", miniproxDesc.Category)
	}
	if !miniproxDesc.SupportsAutoSync {
		t.Fatalf("expected miniprox provider to support auto-sync")
	}

	configKeys := make(map[string]automation.ConfigFieldSchema, len(miniproxDesc.ConfigFields))
	for _, f := range miniproxDesc.ConfigFields {
		configKeys[f.Key] = f
	}
	for _, requiredKey := range []string{"base_url", "insecure_skip_verify", "timeout_seconds"} {
		if _, ok := configKeys[requiredKey]; !ok {
			t.Fatalf("missing config field %q in miniprox descriptor", requiredKey)
		}
	}
	if !configKeys["base_url"].Required {
		t.Fatalf("expected base_url to be required")
	}
	if configKeys["insecure_skip_verify"].Required || configKeys["insecure_skip_verify"].DefaultValue != "false" {
		t.Fatalf("unexpected insecure_skip_verify schema: %+v", configKeys["insecure_skip_verify"])
	}
	if configKeys["timeout_seconds"].Required || configKeys["timeout_seconds"].DefaultValue != "10" {
		t.Fatalf("unexpected timeout_seconds schema: %+v", configKeys["timeout_seconds"])
	}

	if len(miniproxDesc.SecretFields) != 1 || miniproxDesc.SecretFields[0].Key != "api_token" || !miniproxDesc.SecretFields[0].Required {
		t.Fatalf("unexpected secret fields: %+v", miniproxDesc.SecretFields)
	}

	invalidCases := []struct {
		name    string
		payload map[string]any
	}{
		{
			name: "missing base_url",
			payload: map[string]any{
				"name":          "mp-missing-url",
				"provider_type": "miniprox",
				"config":        map[string]any{},
				"secrets":       map[string]string{"api_token": "tok-1"},
			},
		},
		{
			name: "non-http base_url scheme",
			payload: map[string]any{
				"name":          "mp-bad-scheme",
				"provider_type": "miniprox",
				"config":        map[string]any{"base_url": "ftp://10.0.10.4:8080"},
				"secrets":       map[string]string{"api_token": "tok-1"},
			},
		},
		{
			name: "timeout_seconds below minimum",
			payload: map[string]any{
				"name":          "mp-timeout-low",
				"provider_type": "miniprox",
				"config":        map[string]any{"base_url": "http://10.0.10.4:8080", "timeout_seconds": 0},
				"secrets":       map[string]string{"api_token": "tok-1"},
			},
		},
		{
			name: "timeout_seconds above maximum",
			payload: map[string]any{
				"name":          "mp-timeout-high",
				"provider_type": "miniprox",
				"config":        map[string]any{"base_url": "http://10.0.10.4:8080", "timeout_seconds": 121},
				"secrets":       map[string]string{"api_token": "tok-1"},
			},
		},
		{
			name: "missing api_token secret",
			payload: map[string]any{
				"name":          "mp-missing-token",
				"provider_type": "miniprox",
				"config":        map[string]any{"base_url": "http://10.0.10.4:8080"},
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postJSON(t, env.handler, "/api/v1/automation/targets", tc.payload, env.cookie)
			if rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("expected 400/422 for %s, got %d: %s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestMiniproxTargetCRUDMaskingPartialUpdateAndConnectivity(t *testing.T) {
	t.Parallel()

	env := newAutomationTestEnv(t, generateTestHexKey(t))

	var expectedToken atomic.Value
	expectedToken.Store("miniprox-initial-token-42")
	var serverMode atomic.Value
	serverMode.Store("ok")
	var mutated atomic.Bool

	fakeMiniprox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			mutated.Store(true)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path != "/api/v1/routes" {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		mode := serverMode.Load().(string)
		if mode == "invalid_json" {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>not json</html>"))
			return
		}

		tok := expectedToken.Load().(string)
		if mode == "status_502" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "upstream gateway rejected token " + tok,
			})
			return
		}

		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "invalid bearer token",
			})
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version": 3,
			"routes": []map[string]any{
				{
					"id":          "manual-grafana",
					"host":        "grafana.homelab.local",
					"upstreamUrl": "http://10.0.10.20:3000",
					"tlsEnabled":  true,
				},
				{
					"id":          "homa-rt-1",
					"host":        "wiki.homelab.local",
					"upstreamUrl": "http://10.0.10.21:8080",
					"tlsEnabled":  false,
				},
			},
		})
	}))
	t.Cleanup(fakeMiniprox.Close)

	parsedURL, err := url.Parse(fakeMiniprox.URL)
	if err != nil {
		t.Fatalf("parse fake server url: %v", err)
	}

	// 1. Create miniprox target with secret Bearer token.
	initialToken := "miniprox-initial-token-42"
	createRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "miniprox-edge",
		"provider_type": "miniprox",
		"config": map[string]any{
			"base_url":             fakeMiniprox.URL,
			"insecure_skip_verify": false,
			"timeout_seconds":      5,
		},
		"secrets": map[string]string{
			"api_token": initialToken,
		},
		"enabled":   true,
		"auto_sync": true,
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create miniprox target: expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	if strings.Contains(createRec.Body.String(), initialToken) {
		t.Fatalf("create response leaked plaintext api_token")
	}

	var created automation.Target
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created target: %v", err)
	}
	if created.ProviderDisplayName != "miniprox Reverse Proxy" || created.Category != "reverse_proxy" {
		t.Fatalf("unexpected provider metadata: %+v", created)
	}
	if len(created.Secrets) != 1 || !created.Secrets[0].Configured || created.Secrets[0].MaskedValue != automation.MaskedSecretPlaceholder {
		t.Fatalf("expected masked configured api_token secret, got %+v", created.Secrets)
	}

	// 2. TestConnection success reports endpoint host and visible routes_count without mutating.
	testOKRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	if testOKRec.Code != http.StatusOK {
		t.Fatalf("test connection (ok): expected 200, got %d: %s", testOKRec.Code, testOKRec.Body.String())
	}
	var okResult automation.ConnectionTestResult
	if err := json.Unmarshal(testOKRec.Body.Bytes(), &okResult); err != nil {
		t.Fatalf("decode ok test result: %v", err)
	}
	if !okResult.OK {
		t.Fatalf("expected ok=true, got %+v", okResult)
	}
	if okResult.LatencyMS < 0 {
		t.Fatalf("expected non-negative latency_ms, got %d", okResult.LatencyMS)
	}
	if okResult.Details["endpoint"] != parsedURL.Host {
		t.Fatalf("expected endpoint=%q, got %q", parsedURL.Host, okResult.Details["endpoint"])
	}
	if okResult.Details["routes_count"] != "2" {
		t.Fatalf("expected routes_count=2, got %q", okResult.Details["routes_count"])
	}
	if !strings.Contains(okResult.Message, "2 routes") {
		t.Fatalf("expected message mentioning 2 routes, got %q", okResult.Message)
	}

	// 3. Invalid config on PATCH update is rejected cleanly.
	invalidPatchRec := patchJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID, map[string]any{
		"config": map[string]any{
			"base_url":        "ftp://10.0.10.4:8080",
			"timeout_seconds": 10,
		},
	}, env.cookie)
	if invalidPatchRec.Code != http.StatusBadRequest && invalidPatchRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid patch base_url: expected 400/422, got %d: %s", invalidPatchRec.Code, invalidPatchRec.Body.String())
	}

	// 4. Edit non-secret config without re-entering api_token -> token stays valid.
	patchRec := patchJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID, map[string]any{
		"name": "miniprox-core",
		"config": map[string]any{
			"base_url":             fakeMiniprox.URL,
			"insecure_skip_verify": true,
			"timeout_seconds":      15,
		},
	}, env.cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch target without secret: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}

	retestRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	var retestResult automation.ConnectionTestResult
	if err := json.Unmarshal(retestRec.Body.Bytes(), &retestResult); err != nil {
		t.Fatalf("decode retest result: %v", err)
	}
	if !retestResult.OK {
		t.Fatalf("expected stored token to keep working after non-secret edit, got %+v", retestResult)
	}

	// 4. 401 Unauthorized surfaces ErrorResponse.error and never leaks token.
	expectedToken.Store("rotated-token-on-server")
	unauthRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	var unauthResult automation.ConnectionTestResult
	if err := json.Unmarshal(unauthRec.Body.Bytes(), &unauthResult); err != nil {
		t.Fatalf("decode 401 test result: %v", err)
	}
	if unauthResult.OK {
		t.Fatalf("expected ok=false on 401, got %+v", unauthResult)
	}
	if !strings.Contains(unauthResult.Message, "401") || !strings.Contains(unauthResult.Message, "invalid bearer token") {
		t.Fatalf("expected 401 and ErrorResponse.error in message, got %q", unauthResult.Message)
	}
	if strings.Contains(unauthResult.Message, initialToken) {
		t.Fatalf("401 error message leaked api_token")
	}

	// 5. Rotate api_token explicitly -> succeeds again.
	rotateRec := patchJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID, map[string]any{
		"secrets": map[string]string{"api_token": "rotated-token-on-server"},
	}, env.cookie)
	if rotateRec.Code != http.StatusOK {
		t.Fatalf("rotate secret: expected 200, got %d: %s", rotateRec.Code, rotateRec.Body.String())
	}
	afterRotateRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	var afterRotateResult automation.ConnectionTestResult
	if err := json.Unmarshal(afterRotateRec.Body.Bytes(), &afterRotateResult); err != nil {
		t.Fatalf("decode post-rotation result: %v", err)
	}
	if !afterRotateResult.OK {
		t.Fatalf("expected ok=true after token rotation, got %+v", afterRotateResult)
	}

	// 6. Unexpected HTTP status sanitizes echoed secret.
	serverMode.Store("status_502")
	err502Rec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	var err502Result automation.ConnectionTestResult
	if err := json.Unmarshal(err502Rec.Body.Bytes(), &err502Result); err != nil {
		t.Fatalf("decode 502 result: %v", err)
	}
	if err502Result.OK {
		t.Fatalf("expected ok=false on 502, got %+v", err502Result)
	}
	if !strings.Contains(err502Result.Message, "502") {
		t.Fatalf("expected 502 in message, got %q", err502Result.Message)
	}
	if strings.Contains(err502Result.Message, "rotated-token-on-server") {
		t.Fatalf("502 error message leaked api_token: %q", err502Result.Message)
	}

	// 7. Invalid JSON on 200 OK returns ok=false cleanly.
	serverMode.Store("invalid_json")
	badJSONRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	var badJSONResult automation.ConnectionTestResult
	if err := json.Unmarshal(badJSONRec.Body.Bytes(), &badJSONResult); err != nil {
		t.Fatalf("decode invalid json result: %v", err)
	}
	if badJSONResult.OK || !strings.Contains(strings.ToLower(badJSONResult.Message), "invalid json") {
		t.Fatalf("expected invalid json failure, got %+v", badJSONResult)
	}

	// 8. Unreachable host fails cleanly.
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()

	unreachableRec := patchJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID, map[string]any{
		"config": map[string]any{
			"base_url":        closedURL,
			"timeout_seconds": 2,
		},
	}, env.cookie)
	if unreachableRec.Code != http.StatusOK {
		t.Fatalf("update to closed url: expected 200, got %d: %s", unreachableRec.Code, unreachableRec.Body.String())
	}
	unreachTestRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	var unreachResult automation.ConnectionTestResult
	if err := json.Unmarshal(unreachTestRec.Body.Bytes(), &unreachResult); err != nil {
		t.Fatalf("decode unreachable result: %v", err)
	}
	if unreachResult.OK || !strings.Contains(unreachResult.Message, "Failed to reach miniprox") {
		t.Fatalf("expected unreachable failure, got %+v", unreachResult)
	}

	if mutated.Load() {
		t.Fatalf("TestConnection must be strictly read-only and never mutate remote miniprox state")
	}
}

func TestMiniproxPlanAndApplyAreSafelyStubbed(t *testing.T) {
	t.Parallel()

	p := automation.NewMiniproxProvider(nil)
	ctx := context.Background()
	target := automation.TargetRuntime{
		ID:           "tgt-mp",
		Name:         "miniprox-stub",
		ProviderType: automation.ProviderTypeMiniprox,
	}

	if _, err := p.RenderDesiredState(ctx, target, automation.InventorySnapshot{}); !errors.Is(err, automation.ErrNotImplemented) {
		t.Fatalf("expected ErrNotImplemented from RenderDesiredState, got %v", err)
	}
	if _, err := p.InspectRemoteState(ctx, target); !errors.Is(err, automation.ErrNotImplemented) {
		t.Fatalf("expected ErrNotImplemented from InspectRemoteState, got %v", err)
	}
	if _, err := p.ComputePlan(ctx, target, automation.DesiredState{}, automation.RemoteState{}); !errors.Is(err, automation.ErrNotImplemented) {
		t.Fatalf("expected ErrNotImplemented from ComputePlan, got %v", err)
	}
	if _, err := p.ApplyPlan(ctx, target, automation.PlanResult{}, nil); !errors.Is(err, automation.ErrNotImplemented) {
		t.Fatalf("expected ErrNotImplemented from ApplyPlan, got %v", err)
	}
}
