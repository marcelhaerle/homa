package api_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"golang.org/x/crypto/ssh"

	"homa/internal/api"
	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/db"
	"homa/internal/inventory"
	"homa/internal/secrets"
	"homa/internal/system"
)

type automationTestEnv struct {
	handler http.Handler
	conn    *sql.DB
	cookie  *http.Cookie
	vault   *secrets.Vault
}

func newAutomationTestEnv(t *testing.T, masterKey string) automationTestEnv {
	t.Helper()

	ctx := context.Background()
	conn, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("close db: %v", closeErr)
		}
	})

	sysSvc := system.NewService(db.NewSQLiteSystemRepository(conn), "0.1.0-test")
	authSvc := auth.NewService(db.NewSQLiteAuthRepository(conn))
	invSvc := inventory.NewService(db.NewSQLiteInventoryRepository(conn))
	vault := secrets.NewVault(masterKey)
	autoRepo := db.NewSQLiteAutomationRepository(conn)
	autoSvc := automation.NewService(autoRepo, vault, automation.DefaultRegistry(nil))

	staticFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html><body>Homa App</body></html>")},
	}

	handler := api.NewServer(api.Dependencies{
		System:     sysSvc,
		Auth:       authSvc,
		Inventory:  invSvc,
		Automation: autoSvc,
		StaticFS:   staticFS,
	}).Handler()

	bootRec := postJSON(t, handler, "/api/v1/auth/bootstrap", map[string]string{
		"email":        "admin@homelab.local",
		"display_name": "Lab Operator",
		"password":     "correct-horse-battery-staple",
	})
	if bootRec.Code != http.StatusCreated {
		t.Fatalf("bootstrap failed: %d %s", bootRec.Code, bootRec.Body.String())
	}
	cookie := findCookie(bootRec.Result().Cookies(), "homa_session")
	if cookie == nil {
		t.Fatalf("expected homa_session cookie")
	}

	return automationTestEnv{
		handler: handler,
		conn:    conn,
		cookie:  cookie,
		vault:   vault,
	}
}

func generateTestHexKey(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand key: %v", err)
	}
	return hex.EncodeToString(buf)
}

func generateTestBase64Key(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand key: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func TestAutomationProvidersAndMissingOrInvalidMasterKey(t *testing.T) {
	t.Parallel()

	t.Run("missing master key reports vault_configured=false and fails secret storage cleanly", func(t *testing.T) {
		t.Parallel()
		env := newAutomationTestEnv(t, "")

		provRec := getRequest(t, env.handler, "/api/v1/automation/providers", "", env.cookie)
		if provRec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/automation/providers: expected 200, got %d: %s", provRec.Code, provRec.Body.String())
		}

		var provResp struct {
			VaultConfigured bool   `json:"vault_configured"`
			VaultError      string `json:"vault_error"`
			Providers       []struct {
				Type        string `json:"type"`
				DisplayName string `json:"display_name"`
			} `json:"providers"`
		}
		if err := json.Unmarshal(provRec.Body.Bytes(), &provResp); err != nil {
			t.Fatalf("decode providers response: %v", err)
		}
		if provResp.VaultConfigured {
			t.Fatalf("expected vault_configured=false when HOMA_MASTER_KEY is empty")
		}
		if !strings.Contains(provResp.VaultError, "HOMA_MASTER_KEY") {
			t.Fatalf("expected actionable HOMA_MASTER_KEY error, got %q", provResp.VaultError)
		}
		if len(provResp.Providers) < 2 {
			t.Fatalf("expected built-in technitium_dns and caddy providers, got %+v", provResp.Providers)
		}

		createRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
			"name":          "technitium-primary",
			"provider_type": "technitium_dns",
			"config": map[string]any{
				"base_url": "http://10.0.10.2:5380",
			},
			"secrets": map[string]string{
				"api_token": "super-secret-technitium-token",
			},
		}, env.cookie)
		if createRec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 when storing secrets without master key, got %d: %s", createRec.Code, createRec.Body.String())
		}
		if !strings.Contains(createRec.Body.String(), "HOMA_MASTER_KEY") {
			t.Fatalf("expected actionable HOMA_MASTER_KEY message, got: %s", createRec.Body.String())
		}
		if strings.Contains(createRec.Body.String(), "super-secret-technitium-token") {
			t.Fatalf("error response leaked plaintext secret!")
		}

		// Ensure no partial target or secret row was persisted.
		var targetCount int
		if err := env.conn.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM automation_targets").Scan(&targetCount); err != nil {
			t.Fatalf("count targets: %v", err)
		}
		if targetCount != 0 {
			t.Fatalf("expected 0 persisted targets after vault error, got %d", targetCount)
		}
	})

	t.Run("invalid master key fails cleanly with actionable error", func(t *testing.T) {
		t.Parallel()
		env := newAutomationTestEnv(t, "not-a-valid-32-byte-key")

		createRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
			"name":          "technitium-bad-key",
			"provider_type": "technitium_dns",
			"config": map[string]any{
				"base_url": "http://10.0.10.2:5380",
			},
			"secrets": map[string]string{
				"api_token": "another-secret",
			},
		}, env.cookie)
		if createRec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 for invalid master key, got %d: %s", createRec.Code, createRec.Body.String())
		}
		if !strings.Contains(createRec.Body.String(), "HOMA_MASTER_KEY") {
			t.Fatalf("expected actionable error referencing HOMA_MASTER_KEY, got %s", createRec.Body.String())
		}
	})
}

func TestAutomationTargetEncryptionMaskingPartialUpdatesAndCRUD(t *testing.T) {
	t.Parallel()

	env := newAutomationTestEnv(t, generateTestHexKey(t))

	var expectedToken atomic.Value
	expectedToken.Store("tech-initial-secret-98765")
	var mutated atomic.Bool

	technitiumSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			mutated.Store(true)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path != "/api/zones/list" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("token") != expectedToken.Load().(string) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":       "invalid-token",
				"errorMessage": "Invalid API token.",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"response": map[string]any{
				"zones": []map[string]any{
					{"name": "homelab.local"},
					{"name": "lan.internal"},
				},
			},
		})
	}))
	t.Cleanup(technitiumSrv.Close)

	// 1. Create Technitium target with secret API token.
	secretValue := "tech-initial-secret-98765"
	createRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "technitium-primary",
		"provider_type": "technitium_dns",
		"config": map[string]any{
			"base_url":             technitiumSrv.URL,
			"insecure_skip_verify": false,
			"timeout_seconds":      5,
		},
		"secrets": map[string]string{
			"api_token": secretValue,
		},
		"enabled":   true,
		"auto_sync": false,
		"notes":     "Primary internal DNS server",
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/automation/targets: expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	if strings.Contains(createRec.Body.String(), secretValue) {
		t.Fatalf("create response leaked plaintext secret: %s", createRec.Body.String())
	}

	var created struct {
		ID           string         `json:"id"`
		Name         string         `json:"name"`
		ProviderType string         `json:"provider_type"`
		Config       map[string]any `json:"config"`
		Enabled      bool           `json:"enabled"`
		AutoSync     bool           `json:"auto_sync"`
		Secrets      []struct {
			Key         string `json:"key"`
			Configured  bool   `json:"configured"`
			MaskedValue string `json:"masked_value"`
		} `json:"secrets"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created target: %v", err)
	}
	if created.ID == "" {
		t.Fatalf("expected non-empty target id")
	}
	if len(created.Secrets) != 1 || created.Secrets[0].Key != "api_token" || !created.Secrets[0].Configured || created.Secrets[0].MaskedValue != automation.MaskedSecretPlaceholder {
		t.Fatalf("expected masked api_token status, got %+v", created.Secrets)
	}

	// 2. Verify ciphertext in SQLite: plaintext NEVER appears in automation_targets or target_secrets.
	var storedConfigJSON, storedCiphertext string
	if err := env.conn.QueryRowContext(t.Context(), "SELECT config_json FROM automation_targets WHERE id = ?", created.ID).Scan(&storedConfigJSON); err != nil {
		t.Fatalf("query automation_targets: %v", err)
	}
	if strings.Contains(storedConfigJSON, secretValue) {
		t.Fatalf("plaintext secret leaked into automation_targets.config_json")
	}
	if err := env.conn.QueryRowContext(t.Context(), "SELECT ciphertext FROM target_secrets WHERE target_id = ? AND secret_key = 'api_token'", created.ID).Scan(&storedCiphertext); err != nil {
		t.Fatalf("query target_secrets: %v", err)
	}
	if strings.Contains(storedCiphertext, secretValue) {
		t.Fatalf("plaintext secret stored unencrypted in target_secrets")
	}
	if !strings.HasPrefix(storedCiphertext, "v1:") {
		t.Fatalf("expected versioned AES-256-GCM ciphertext prefix v1:, got %q", storedCiphertext)
	}
	if strings.Contains(createRec.Body.String(), storedCiphertext) {
		t.Fatalf("API response leaked raw ciphertext")
	}

	// Verify ciphertext cannot be decrypted with a different key.
	wrongVault := secrets.NewVault(generateTestHexKey(t))
	if _, err := wrongVault.Decrypt(storedCiphertext, "target:"+created.ID+":secret:api_token"); err == nil {
		t.Fatalf("expected decryption with wrong master key to fail")
	}

	// 3. Duplicate name fails with 409 Conflict.
	dupRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "technitium-primary",
		"provider_type": "technitium_dns",
		"config":        map[string]any{"base_url": technitiumSrv.URL},
		"secrets":       map[string]string{"api_token": "other"},
	}, env.cookie)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate target name, got %d: %s", dupRec.Code, dupRec.Body.String())
	}

	// 4. Test Connection succeeds without mutating remote server.
	testRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	if testRec.Code != http.StatusOK {
		t.Fatalf("POST /test: expected 200, got %d: %s", testRec.Code, testRec.Body.String())
	}
	if strings.Contains(testRec.Body.String(), secretValue) {
		t.Fatalf("test connection response leaked plaintext secret")
	}
	var testRes struct {
		OK      bool              `json:"ok"`
		Message string            `json:"message"`
		Details map[string]string `json:"details"`
	}
	if err := json.Unmarshal(testRec.Body.Bytes(), &testRes); err != nil {
		t.Fatalf("decode test connection response: %v", err)
	}
	if !testRes.OK {
		t.Fatalf("expected ok=true from Technitium test connection, got %+v", testRes)
	}
	if testRes.Details["zones_count"] != "2" {
		t.Fatalf("expected zones_count=2, got %+v", testRes.Details)
	}
	if mutated.Load() {
		t.Fatalf("TestConnection sent a non-GET mutating request to Technitium")
	}

	// 5. Partial update (toggle auto_sync, rename, update notes) WITHOUT re-sending secrets preserves existing secret.
	patchRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/automation/targets/"+created.ID, map[string]any{
		"name":      "technitium-core",
		"auto_sync": true,
		"notes":     "Updated notes without touching credentials",
	}, "", env.cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH target: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}
	if strings.Contains(patchRec.Body.String(), secretValue) {
		t.Fatalf("PATCH response leaked plaintext secret")
	}

	var ciphertextAfterPartial string
	if err := env.conn.QueryRowContext(t.Context(), "SELECT ciphertext FROM target_secrets WHERE target_id = ? AND secret_key = 'api_token'", created.ID).Scan(&ciphertextAfterPartial); err != nil {
		t.Fatalf("query ciphertext after partial update: %v", err)
	}
	if ciphertextAfterPartial != storedCiphertext {
		t.Fatalf("expected untouched secret ciphertext to be preserved on partial update")
	}

	// Re-testing connection confirms preserved secret still authenticates.
	retestRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	if retestRec.Code != http.StatusOK {
		t.Fatalf("retest after partial update: expected 200, got %d", retestRec.Code)
	}
	if err := json.Unmarshal(retestRec.Body.Bytes(), &testRes); err != nil || !testRes.OK {
		t.Fatalf("expected preserved secret to keep authenticating, got %+v (err=%v)", testRes, err)
	}

	// 6. Remote server rotates expected token -> Test Connection reports auth failure cleanly.
	rotatedSecret := "tech-rotated-secret-54321"
	expectedToken.Store(rotatedSecret)

	failTestRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	if failTestRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with ok=false on auth failure, got %d: %s", failTestRec.Code, failTestRec.Body.String())
	}
	if strings.Contains(failTestRec.Body.String(), secretValue) || strings.Contains(failTestRec.Body.String(), rotatedSecret) {
		t.Fatalf("failed test connection leaked secret")
	}
	if err := json.Unmarshal(failTestRec.Body.Bytes(), &testRes); err != nil {
		t.Fatalf("decode failed test: %v", err)
	}
	if testRes.OK {
		t.Fatalf("expected ok=false after remote token rotation")
	}
	if !strings.Contains(strings.ToLower(testRes.Message), "auth") && !strings.Contains(strings.ToLower(testRes.Message), "token") {
		t.Fatalf("expected actionable authentication feedback, got %q", testRes.Message)
	}

	// 7. Explicitly rotate secret via PATCH -> ciphertext changes and Test Connection succeeds again.
	rotateRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/automation/targets/"+created.ID, map[string]any{
		"secrets": map[string]string{
			"api_token": rotatedSecret,
		},
	}, "", env.cookie)
	if rotateRec.Code != http.StatusOK {
		t.Fatalf("PATCH secret rotation: expected 200, got %d: %s", rotateRec.Code, rotateRec.Body.String())
	}
	if strings.Contains(rotateRec.Body.String(), rotatedSecret) {
		t.Fatalf("secret rotation response leaked plaintext secret")
	}

	var ciphertextAfterRotate string
	if err := env.conn.QueryRowContext(t.Context(), "SELECT ciphertext FROM target_secrets WHERE target_id = ? AND secret_key = 'api_token'", created.ID).Scan(&ciphertextAfterRotate); err != nil {
		t.Fatalf("query rotated ciphertext: %v", err)
	}
	if ciphertextAfterRotate == storedCiphertext || strings.Contains(ciphertextAfterRotate, rotatedSecret) {
		t.Fatalf("expected new encrypted ciphertext after rotation")
	}

	afterRotateTestRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+created.ID+"/test", nil, env.cookie)
	if err := json.Unmarshal(afterRotateTestRec.Body.Bytes(), &testRes); err != nil || !testRes.OK {
		t.Fatalf("expected ok=true after secret rotation, got %+v (err=%v)", testRes, err)
	}

	// 8. GET list & detail never leak secrets and reflect auto_sync=true and last_test_status=ok.
	listRec := getRequest(t, env.handler, "/api/v1/automation/targets?provider_type=technitium_dns&auto_sync=true", "", env.cookie)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET targets: expected 200, got %d: %s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), secretValue) || strings.Contains(listRec.Body.String(), rotatedSecret) {
		t.Fatalf("GET targets list leaked plaintext secret")
	}
	var listResp struct {
		Items []struct {
			ID             string `json:"id"`
			Name           string `json:"name"`
			AutoSync       bool   `json:"auto_sync"`
			LastTestStatus string `json:"last_test_status"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list targets: %v", err)
	}
	if listResp.Total != 1 || listResp.Items[0].Name != "technitium-core" || !listResp.Items[0].AutoSync || listResp.Items[0].LastTestStatus != "ok" {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// 9. Delete target cascades target_secrets.
	delRec := doRequest(t, env.handler, http.MethodDelete, "/api/v1/automation/targets/"+created.ID, nil, "", env.cookie)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE target: expected 204, got %d: %s", delRec.Code, delRec.Body.String())
	}
	var remainingSecrets int
	if err := env.conn.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM target_secrets WHERE target_id = ?", created.ID).Scan(&remainingSecrets); err != nil {
		t.Fatalf("count remaining secrets: %v", err)
	}
	if remainingSecrets != 0 {
		t.Fatalf("expected target_secrets to cascade delete, got %d remaining", remainingSecrets)
	}
}

func TestCaddyTargetsConnectivityAcrossAdaptersAndScopes(t *testing.T) {
	t.Parallel()

	// Exercise base64-encoded 32-byte master key as well.
	env := newAutomationTestEnv(t, generateTestBase64Key(t))

	// 1. Caddy Admin API httptest.Server double (strictly GET /config/).
	const caddyToken = "caddy-admin-secret-token"
	var caddyMutated atomic.Bool
	caddySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			caddyMutated.Store(true)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path != "/config/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+caddyToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apps":{"http":{"servers":{}}}}`))
	}))
	t.Cleanup(caddySrv.Close)

	createAdminRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "caddy-edge",
		"provider_type": "caddy",
		"config": map[string]any{
			"delivery_mode": "admin_api",
			"admin_url":     caddySrv.URL,
		},
		"secrets": map[string]string{
			"admin_api_token": caddyToken,
		},
	}, env.cookie)
	if createAdminRec.Code != http.StatusCreated {
		t.Fatalf("create caddy admin_api target: %d %s", createAdminRec.Code, createAdminRec.Body.String())
	}
	var caddyAdmin struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createAdminRec.Body.Bytes(), &caddyAdmin)

	testAdminRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+caddyAdmin.ID+"/test", nil, env.cookie)
	if testAdminRec.Code != http.StatusOK {
		t.Fatalf("test caddy admin_api: %d %s", testAdminRec.Code, testAdminRec.Body.String())
	}
	var testOut struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(testAdminRec.Body.Bytes(), &testOut)
	if !testOut.OK {
		t.Fatalf("expected caddy admin_api test ok=true, got %+v", testOut)
	}
	if caddyMutated.Load() {
		t.Fatalf("caddy admin_api test performed mutating request")
	}

	// Clearing optional admin_api_token succeeds and subsequent test fails auth cleanly (401).
	clearRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/automation/targets/"+caddyAdmin.ID, map[string]any{
		"clear_secrets": []string{"admin_api_token"},
	}, "", env.cookie)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear optional secret: %d %s", clearRec.Code, clearRec.Body.String())
	}
	unauthTestRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+caddyAdmin.ID+"/test", nil, env.cookie)
	_ = json.Unmarshal(unauthTestRec.Body.Bytes(), &testOut)
	if testOut.OK {
		t.Fatalf("expected caddy admin_api test ok=false after clearing required bearer token")
	}

	// 2. Caddy Local File adapter connectivity check against temp dir (non-mutating).
	tmpDir := t.TempDir()
	snippetPath := filepath.Join(tmpDir, "homa.caddy")
	createFileRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "caddy-local-file",
		"provider_type": "caddy",
		"config": map[string]any{
			"delivery_mode": "local_file",
			"file_path":     snippetPath,
		},
	}, env.cookie)
	if createFileRec.Code != http.StatusCreated {
		t.Fatalf("create caddy local_file target: %d %s", createFileRec.Code, createFileRec.Body.String())
	}
	var caddyFile struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createFileRec.Body.Bytes(), &caddyFile)

	testFileRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+caddyFile.ID+"/test", nil, env.cookie)
	_ = json.Unmarshal(testFileRec.Body.Bytes(), &testOut)
	if !testOut.OK {
		t.Fatalf("expected local_file test ok=true for valid temp dir, got %+v", testOut)
	}

	// 3. Caddy SSH/SFTP adapter connectivity check against in-process Go SSH server with passphrase-encrypted key.
	sshHost, sshPort, clientKeyPEM, passphrase, serverHostKey := startTestSSHServer(t, "caddy")
	createSSHRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "caddy-ssh-node",
		"provider_type": "caddy",
		"config": map[string]any{
			"delivery_mode":    "ssh_sftp",
			"ssh_host":         sshHost,
			"ssh_port":         sshPort,
			"ssh_user":         "caddy",
			"remote_file_path": "/etc/caddy/conf.d/homa.caddy",
			"ssh_host_key":     serverHostKey,
		},
		"secrets": map[string]string{
			"ssh_private_key": clientKeyPEM,
			"ssh_passphrase":  passphrase,
		},
	}, env.cookie)
	if createSSHRec.Code != http.StatusCreated {
		t.Fatalf("create caddy ssh_sftp target: %d %s", createSSHRec.Code, createSSHRec.Body.String())
	}
	if strings.Contains(createSSHRec.Body.String(), "BEGIN OPENSSH PRIVATE KEY") || strings.Contains(createSSHRec.Body.String(), passphrase) {
		t.Fatalf("caddy ssh response leaked private key or passphrase")
	}
	var caddySSH struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createSSHRec.Body.Bytes(), &caddySSH)

	testSSHRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+caddySSH.ID+"/test", nil, env.cookie)
	_ = json.Unmarshal(testSSHRec.Body.Bytes(), &testOut)
	if !testOut.OK {
		t.Fatalf("expected ssh_sftp test ok=true against in-process SSH server, got %+v", testOut)
	}

	// Switching Caddy target from ssh_sftp to local_file automatically purges orphaned SSH secrets.
	switchModeRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/automation/targets/"+caddySSH.ID, map[string]any{
		"config": map[string]any{
			"delivery_mode": "local_file",
			"file_path":     filepath.Join(tmpDir, "switched.caddy"),
		},
	}, "", env.cookie)
	if switchModeRec.Code != http.StatusOK {
		t.Fatalf("switch Caddy delivery_mode to local_file: %d %s", switchModeRec.Code, switchModeRec.Body.String())
	}
	var orphanedCount int
	if err := env.conn.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM target_secrets WHERE target_id = ?", caddySSH.ID).Scan(&orphanedCount); err != nil {
		t.Fatalf("count orphaned secrets after mode switch: %v", err)
	}
	if orphanedCount != 0 {
		t.Fatalf("expected orphaned SSH secrets to be purged on mode switch, got %d", orphanedCount)
	}

	// 4. API token scope enforcement: read-only token cannot mutate/test, automation token can.
	readTokRec := postJSON(t, env.handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "reader",
		"scopes": []string{"read"},
	}, env.cookie)
	var readTok struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(readTokRec.Body.Bytes(), &readTok)

	if rec := getRequest(t, env.handler, "/api/v1/automation/targets", readTok.Secret); rec.Code != http.StatusOK {
		t.Fatalf("expected read token to list targets (200), got %d", rec.Code)
	}
	if rec := doRequest(t, env.handler, http.MethodPost, "/api/v1/automation/targets/"+caddyFile.ID+"/test", nil, readTok.Secret); rec.Code != http.StatusForbidden {
		t.Fatalf("expected read-only token to get 403 on test connection, got %d", rec.Code)
	}

	autoTokRec := postJSON(t, env.handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "runner",
		"scopes": []string{"automation"},
	}, env.cookie)
	var autoTok struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(autoTokRec.Body.Bytes(), &autoTok)

	if rec := doRequest(t, env.handler, http.MethodPost, "/api/v1/automation/targets/"+caddyFile.ID+"/test", nil, autoTok.Secret); rec.Code != http.StatusOK {
		t.Fatalf("expected automation token to execute test connection (200), got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAutomationTargetValidationAndSecretErrorRedaction(t *testing.T) {
	t.Parallel()

	env := newAutomationTestEnv(t, generateTestHexKey(t))

	// Missing required api_token on Technitium create -> 422.
	missingSecretRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "tech-no-secret",
		"provider_type": "technitium_dns",
		"config":        map[string]any{"base_url": "http://10.0.10.2:5380"},
	}, env.cookie)
	if missingSecretRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when api_token missing, got %d: %s", missingSecretRec.Code, missingSecretRec.Body.String())
	}

	// Non-HTTP scheme rejected -> 422.
	badURLRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "tech-bad-url",
		"provider_type": "technitium_dns",
		"config":        map[string]any{"base_url": "ftp://10.0.10.2:5380"},
		"secrets":       map[string]string{"api_token": "tok"},
	}, env.cookie)
	if badURLRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for non-http base_url, got %d: %s", badURLRec.Code, badURLRec.Body.String())
	}

	// Create valid Technitium target pointing to an unreachable loopback port to verify error redaction.
	closedLn, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen temp port: %v", err)
	}
	deadAddr := closedLn.Addr().String()
	_ = closedLn.Close()

	const unreachSecret = "ultra-secret-must-not-appear-in-errors"
	createRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "tech-unreachable",
		"provider_type": "technitium_dns",
		"config": map[string]any{
			"base_url":        "http://" + deadAddr,
			"timeout_seconds": 2,
		},
		"secrets": map[string]string{"api_token": unreachSecret},
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create unreachable target: %d %s", createRec.Code, createRec.Body.String())
	}
	var target struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &target)

	// Clearing required api_token must be rejected with 422.
	clearReqRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/automation/targets/"+target.ID, map[string]any{
		"clear_secrets": []string{"api_token"},
	}, "", env.cookie)
	if clearReqRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when clearing required api_token, got %d: %s", clearReqRec.Code, clearReqRec.Body.String())
	}

	// Sending blank api_token on PATCH must preserve existing secret (not fail or wipe it).
	blankPatchRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/automation/targets/"+target.ID, map[string]any{
		"secrets": map[string]string{"api_token": "   "},
		"enabled": false,
	}, "", env.cookie)
	if blankPatchRec.Code != http.StatusOK {
		t.Fatalf("expected 200 when PATCH sends blank secret value, got %d: %s", blankPatchRec.Code, blankPatchRec.Body.String())
	}

	// Unreachable test connection returns ok=false and NEVER leaks token from query URL error.
	testRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+target.ID+"/test", nil, env.cookie)
	if testRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on unreachable test connection, got %d: %s", testRec.Code, testRec.Body.String())
	}
	if strings.Contains(testRec.Body.String(), unreachSecret) {
		t.Fatalf("unreachable connection error leaked API token: %s", testRec.Body.String())
	}
	var testOut struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(testRec.Body.Bytes(), &testOut)
	if testOut.OK {
		t.Fatalf("expected ok=false for closed port")
	}
}

func startTestSSHServer(t *testing.T, expectedUser string) (host string, port int, clientPrivateKeyPEM string, passphrase string, serverAuthorizedKey string) {
	t.Helper()

	passphrase = "homelab-key-passphrase"

	clientPub, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate client ed25519 key: %v", err)
	}
	sshClientPub, err := ssh.NewPublicKey(clientPub)
	if err != nil {
		t.Fatalf("ssh client public key: %v", err)
	}
	pemBlock, err := ssh.MarshalPrivateKeyWithPassphrase(clientPriv, "test-client", []byte(passphrase))
	if err != nil {
		t.Fatalf("marshal encrypted private key: %v", err)
	}
	clientPrivateKeyPEM = string(pem.EncodeToMemory(pemBlock))

	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host ed25519 key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}
	serverAuthorizedKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(hostSigner.PublicKey())))

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if conn.User() == expectedUser && string(key.Marshal()) == string(sshClientPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, ssh.ErrNoAuth
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ssh: %v", err)
	}
	t.Cleanup(func() {
		_ = ln.Close()
	})

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				srvConn, chans, reqs, handshakeErr := ssh.NewServerConn(c, cfg)
				if handshakeErr != nil {
					return
				}
				defer func() { _ = srvConn.Close() }()
				go ssh.DiscardRequests(reqs)
				for newCh := range chans {
					_ = newCh.Reject(ssh.Prohibited, "read-only connectivity check")
				}
			}(conn)
		}
	}()

	tcpHost, tcpPortStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split ssh addr: %v", err)
	}
	tcpPort, err := strconv.Atoi(tcpPortStr)
	if err != nil {
		t.Fatalf("parse ssh port: %v", err)
	}
	return tcpHost, tcpPort, clientPrivateKeyPEM, passphrase, serverAuthorizedKey
}
