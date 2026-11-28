package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	// CaddyDeliveryAdminAPI delivers Caddyfile snippets via Caddy's HTTP Admin API.
	CaddyDeliveryAdminAPI = "admin_api"
	// CaddyDeliveryLocalFile delivers Caddyfile snippets atomically to a mounted local path.
	CaddyDeliveryLocalFile = "local_file"
	// CaddyDeliverySSHSFTP delivers Caddyfile snippets over SSH/SFTP and reloads remotely.
	CaddyDeliverySSHSFTP = "ssh_sftp"

	defaultSSHPort           = 22
	maxCaddyAPIResponseBytes = 16 << 20
)

// CaddyProvider integrates Homa with Caddy reverse proxy instances across Admin API,
// local mounted file, and SSH/SFTP delivery adapters.
type CaddyProvider struct {
	baseClient *http.Client
}

// NewCaddyProvider creates a Caddy automation provider.
func NewCaddyProvider(httpClient *http.Client) *CaddyProvider {
	return &CaddyProvider{
		baseClient: httpClient,
	}
}

// Descriptor returns metadata and configuration/secret schema for Caddy.
func (p *CaddyProvider) Descriptor() ProviderDescriptor {
	return ProviderDescriptor{
		Type:             ProviderTypeCaddy,
		DisplayName:      "Caddy Reverse Proxy",
		Category:         CategoryReverseProxy,
		Description:      "Render deterministic Caddyfile route snippets and deliver them via Caddy Admin API, local mounted file, or SSH/SFTP.",
		SupportsAutoSync: true,
		DeliveryModes: []FieldOption{
			{Value: CaddyDeliveryAdminAPI, Label: "Caddy Admin API"},
			{Value: CaddyDeliveryLocalFile, Label: "Local Mounted File"},
			{Value: CaddyDeliverySSHSFTP, Label: "SSH / SFTP"},
		},
		ConfigFields: []ConfigFieldSchema{
			{
				Key:          "delivery_mode",
				Label:        "Delivery Adapter",
				Type:         "select",
				Required:     true,
				DefaultValue: CaddyDeliveryAdminAPI,
				Description:  "How Homa delivers rendered Caddyfile configuration to this Caddy instance.",
				Options: []FieldOption{
					{Value: CaddyDeliveryAdminAPI, Label: "Caddy Admin API"},
					{Value: CaddyDeliveryLocalFile, Label: "Local Mounted File"},
					{Value: CaddyDeliverySSHSFTP, Label: "SSH / SFTP"},
				},
			},
			{
				Key:          "admin_url",
				Label:        "Admin API URL",
				Type:         "url",
				Required:     true,
				Placeholder:  "http://10.0.10.3:2019",
				Description:  "HTTP or HTTPS URL of Caddy's Admin API endpoint.",
				DeliveryMode: CaddyDeliveryAdminAPI,
			},
			{
				Key:          "insecure_skip_verify",
				Label:        "Skip TLS Verification",
				Type:         "boolean",
				Required:     false,
				DefaultValue: "false",
				Description:  "Allow self-signed HTTPS certificates when contacting the Caddy Admin API.",
				DeliveryMode: CaddyDeliveryAdminAPI,
			},
			{
				Key:          "custom_import_path",
				Label:        "Custom Directives Import Path (optional)",
				Type:         "string",
				Required:     false,
				Placeholder:  "/etc/caddy/custom.caddy",
				Description:  "Optional path or glob emitted as an `import` directive at the top of the rendered Caddyfile to preserve custom operator directives.",
				DeliveryMode: CaddyDeliveryAdminAPI,
			},
			{
				Key:          "file_path",
				Label:        "Snippet File Path",
				Type:         "string",
				Required:     true,
				Placeholder:  "/etc/caddy/conf.d/homa.caddy",
				Description:  "Mounted path where Homa writes the managed .caddy snippet.",
				DeliveryMode: CaddyDeliveryLocalFile,
			},
			{
				Key:          "reload_command",
				Label:        "Reload Command (optional)",
				Type:         "string",
				Required:     false,
				Placeholder:  "caddy reload --config /etc/caddy/Caddyfile",
				Description:  "Optional command invoked after updating the local snippet file.",
				DeliveryMode: CaddyDeliveryLocalFile,
			},
			{
				Key:          "reload_url",
				Label:        "Reload Endpoint URL (optional)",
				Type:         "url",
				Required:     false,
				Placeholder:  "http://127.0.0.1:8081/reload",
				Description:  "Optional HTTP reload webhook/sidecar endpoint triggered via POST after writing the local snippet file.",
				DeliveryMode: CaddyDeliveryLocalFile,
			},
			{
				Key:          "ssh_host",
				Label:        "SSH Host",
				Type:         "string",
				Required:     true,
				Placeholder:  "10.0.10.3",
				Description:  "Hostname or IP address of the Caddy server.",
				DeliveryMode: CaddyDeliverySSHSFTP,
			},
			{
				Key:          "ssh_port",
				Label:        "SSH Port",
				Type:         "number",
				Required:     false,
				Placeholder:  "22",
				DefaultValue: "22",
				Description:  "TCP port for SSH connections (1–65535).",
				DeliveryMode: CaddyDeliverySSHSFTP,
			},
			{
				Key:          "ssh_user",
				Label:        "SSH Username",
				Type:         "string",
				Required:     true,
				Placeholder:  "caddy",
				Description:  "Remote user account with write permission to the managed snippet path.",
				DeliveryMode: CaddyDeliverySSHSFTP,
			},
			{
				Key:          "remote_file_path",
				Label:        "Remote Snippet Path",
				Type:         "string",
				Required:     true,
				Placeholder:  "/etc/caddy/conf.d/homa.caddy",
				Description:  "Remote filesystem path where Homa uploads the managed .caddy snippet.",
				DeliveryMode: CaddyDeliverySSHSFTP,
			},
			{
				Key:          "caddy_config_path",
				Label:        "Remote Caddyfile Path (optional)",
				Type:         "string",
				Required:     false,
				Placeholder:  "/etc/caddy/Caddyfile",
				Description:  "Root Caddyfile passed to remote caddy validate and caddy reload commands.",
				DeliveryMode: CaddyDeliverySSHSFTP,
			},
			{
				Key:          "ssh_host_key",
				Label:        "Pinned SSH Host Public Key (optional)",
				Type:         "string",
				Required:     false,
				Placeholder:  "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA...",
				Description:  "Optional OpenSSH authorized_keys line to pin the remote server's host key.",
				DeliveryMode: CaddyDeliverySSHSFTP,
			},
			{
				Key:          "timeout_seconds",
				Label:        "Connection Timeout (seconds)",
				Type:         "number",
				Required:     false,
				Placeholder:  "10",
				DefaultValue: "10",
				Description:  "Network timeout for Admin API or SSH operations (1–120 seconds).",
			},
		},
		SecretFields: []SecretFieldSchema{
			{
				Key:          "admin_api_token",
				Label:        "Admin API Token (optional)",
				Multiline:    false,
				Required:     false,
				Placeholder:  "Optional bearer token for proxied Admin API",
				Description:  "Sent as an Authorization Bearer header when your Caddy Admin API requires authentication.",
				DeliveryMode: CaddyDeliveryAdminAPI,
			},
			{
				Key:          "ssh_private_key",
				Label:        "SSH Private Key",
				Multiline:    true,
				Required:     true,
				Placeholder:  "-----BEGIN OPENSSH PRIVATE KEY-----\n...",
				Description:  "PEM/OpenSSH private key used to authenticate to the Caddy host over SSH.",
				DeliveryMode: CaddyDeliverySSHSFTP,
			},
			{
				Key:          "ssh_passphrase",
				Label:        "SSH Key Passphrase (optional)",
				Multiline:    false,
				Required:     false,
				Placeholder:  "Leave blank if key has no passphrase",
				Description:  "Passphrase to unlock an encrypted SSH private key.",
				DeliveryMode: CaddyDeliverySSHSFTP,
			},
		},
	}
}

// ValidateConfig validates Caddy target configuration for the selected delivery mode.
func (p *CaddyProvider) ValidateConfig(config map[string]any, configuredSecrets map[string]bool) error {
	mode, err := requiredStringConfig(config, "delivery_mode")
	if err != nil {
		return err
	}

	if _, err := optionalTimeoutConfig(config, "timeout_seconds"); err != nil {
		return err
	}

	switch mode {
	case CaddyDeliveryAdminAPI:
		adminURL, err := requiredStringConfig(config, "admin_url")
		if err != nil {
			return err
		}
		if err := validateHTTPURL("admin_url", adminURL); err != nil {
			return err
		}
		if _, err := optionalBoolConfig(config, "insecure_skip_verify"); err != nil {
			return err
		}
		if importPath, err := optionalStringConfig(config, "custom_import_path"); err != nil {
			return err
		} else if strings.ContainsAny(importPath, "\r\n\x00") {
			return fmt.Errorf("%w: custom_import_path cannot contain newlines or null bytes", ErrValidation)
		}
		return nil

	case CaddyDeliveryLocalFile:
		filePath, err := requiredStringConfig(config, "file_path")
		if err != nil {
			return err
		}
		if strings.ContainsRune(filePath, '\x00') {
			return fmt.Errorf("%w: file_path contains invalid characters", ErrValidation)
		}
		if _, err := optionalStringConfig(config, "reload_command"); err != nil {
			return err
		}
		if reloadURL, err := optionalStringConfig(config, "reload_url"); err != nil {
			return err
		} else if reloadURL != "" {
			if err := validateHTTPURL("reload_url", reloadURL); err != nil {
				return err
			}
		}
		return nil

	case CaddyDeliverySSHSFTP:
		if _, err := requiredStringConfig(config, "ssh_host"); err != nil {
			return err
		}
		if _, err := requiredStringConfig(config, "ssh_user"); err != nil {
			return err
		}
		if _, err := requiredStringConfig(config, "remote_file_path"); err != nil {
			return err
		}
		port, err := optionalIntConfig(config, "ssh_port", defaultSSHPort)
		if err != nil {
			return err
		}
		if port < 1 || port > 65535 {
			return fmt.Errorf("%w: ssh_port must be between 1 and 65535", ErrValidation)
		}
		hostKey, err := optionalStringConfig(config, "ssh_host_key")
		if err != nil {
			return err
		}
		if hostKey != "" {
			if _, _, _, _, parseErr := ssh.ParseAuthorizedKey([]byte(hostKey)); parseErr != nil {
				return fmt.Errorf("%w: ssh_host_key must be a valid OpenSSH public key", ErrValidation)
			}
		}
		if _, err := optionalStringConfig(config, "caddy_config_path"); err != nil {
			return err
		}
		if !configuredSecrets["ssh_private_key"] {
			return fmt.Errorf("%w: ssh_private_key secret is required for Caddy SSH/SFTP targets", ErrValidation)
		}
		return nil

	default:
		return fmt.Errorf("%w: delivery_mode must be one of %s, %s, or %s", ErrValidation, CaddyDeliveryAdminAPI, CaddyDeliveryLocalFile, CaddyDeliverySSHSFTP)
	}
}

// TestConnection verifies reachability and authentication for the configured Caddy delivery adapter
// without mutating remote or local Caddy configuration.
func (p *CaddyProvider) TestConnection(ctx context.Context, target TargetRuntime) (ConnectionTestResult, error) {
	mode, ok := target.Config["delivery_mode"].(string)
	mode = strings.TrimSpace(mode)
	if !ok || mode == "" {
		return ConnectionTestResult{
			OK:        false,
			Message:   "delivery_mode is required for Caddy targets.",
			CheckedAt: time.Now().UTC(),
		}, nil
	}

	switch mode {
	case CaddyDeliveryAdminAPI:
		return p.testAdminAPI(ctx, target), nil
	case CaddyDeliveryLocalFile:
		return p.testLocalFile(target), nil
	case CaddyDeliverySSHSFTP:
		return p.testSSH(ctx, target), nil
	default:
		return ConnectionTestResult{
			OK:        false,
			Message:   fmt.Sprintf("Unsupported Caddy delivery mode %q.", mode),
			CheckedAt: time.Now().UTC(),
		}, nil
	}
}

func (p *CaddyProvider) testAdminAPI(ctx context.Context, target TargetRuntime) ConnectionTestResult {
	finish := newConnectionTestFinish()

	adminURLRaw, err := requiredStringConfig(target.Config, "admin_url")
	if err != nil {
		return finish(false, err.Error(), nil)
	}
	parsedBase, err := url.Parse(strings.TrimRight(adminURLRaw, "/"))
	if err != nil {
		return finish(false, "Invalid Caddy admin_url.", nil)
	}

	skipVerify, _ := optionalBoolConfig(target.Config, "insecure_skip_verify")
	timeoutSec, _ := optionalTimeoutConfig(target.Config, "timeout_seconds")
	token := strings.TrimSpace(target.Secrets["admin_api_token"])

	endpoint := *parsedBase
	endpoint.Path = strings.TrimRight(parsedBase.Path, "/") + "/config/"

	client := buildHTTPClient(p.baseClient, time.Duration(timeoutSec)*time.Second, skipVerify)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return finish(false, "Failed to build Caddy Admin API request.", nil)
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return finish(false, fmt.Sprintf("Failed to reach Caddy Admin API at %s: %s", parsedBase.Host, sanitizeHTTPError(err, token)), nil)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxTestResponseBytes))
	if err != nil {
		return finish(false, "Connected to Caddy Admin API, but failed to read response body.", nil)
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return finish(false, fmt.Sprintf("Caddy Admin API rejected authentication (HTTP %d).", resp.StatusCode), map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		})
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return finish(false, fmt.Sprintf("Caddy Admin API returned unexpected HTTP status %d.", resp.StatusCode), map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		})
	}

	var configDoc any
	if err := json.Unmarshal(bodyBytes, &configDoc); err != nil {
		return finish(false, "Caddy Admin API responded with non-JSON data; verify admin_url points to Caddy's Admin API.", map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		})
	}

	return finish(true, fmt.Sprintf("Connected to Caddy Admin API at %s.", parsedBase.Host), map[string]string{
		"delivery_mode": CaddyDeliveryAdminAPI,
		"endpoint":      parsedBase.Host,
		"http_status":   strconv.Itoa(resp.StatusCode),
	})
}

func (p *CaddyProvider) testLocalFile(target TargetRuntime) ConnectionTestResult {
	finish := newConnectionTestFinish()

	filePath, err := requiredStringConfig(target.Config, "file_path")
	if err != nil {
		return finish(false, err.Error(), nil)
	}
	parentDir := filepath.Dir(filePath)
	info, err := os.Stat(parentDir)
	if err != nil {
		return finish(false, fmt.Sprintf("Target directory %q is not accessible: %v", parentDir, err), map[string]string{
			"delivery_mode": CaddyDeliveryLocalFile,
			"directory":     parentDir,
		})
	}
	if !info.IsDir() {
		return finish(false, fmt.Sprintf("Target parent path %q is not a directory.", parentDir), map[string]string{
			"delivery_mode": CaddyDeliveryLocalFile,
			"directory":     parentDir,
		})
	}

	fileState := "not_created_yet"
	if fileInfo, statErr := os.Stat(filePath); statErr == nil {
		if fileInfo.IsDir() {
			return finish(false, fmt.Sprintf("Configured file_path %q is a directory, not a file.", filePath), map[string]string{
				"delivery_mode": CaddyDeliveryLocalFile,
			})
		}
		fileState = "exists"
	} else if !os.IsNotExist(statErr) {
		return finish(false, fmt.Sprintf("Could not inspect %q: %v", filePath, statErr), map[string]string{
			"delivery_mode": CaddyDeliveryLocalFile,
		})
	}

	return finish(true, fmt.Sprintf("Local target directory %q is accessible.", parentDir), map[string]string{
		"delivery_mode": CaddyDeliveryLocalFile,
		"directory":     parentDir,
		"file_state":    fileState,
	})
}

func (p *CaddyProvider) testSSH(ctx context.Context, target TargetRuntime) ConnectionTestResult {
	finish := newConnectionTestFinish()

	host, err := requiredStringConfig(target.Config, "ssh_host")
	if err != nil {
		return finish(false, err.Error(), nil)
	}
	user, err := requiredStringConfig(target.Config, "ssh_user")
	if err != nil {
		return finish(false, err.Error(), nil)
	}
	port, err := optionalIntConfig(target.Config, "ssh_port", defaultSSHPort)
	if err != nil {
		return finish(false, err.Error(), nil)
	}
	timeoutSec, _ := optionalTimeoutConfig(target.Config, "timeout_seconds")

	privateKey := strings.TrimSpace(target.Secrets["ssh_private_key"])
	if privateKey == "" {
		return finish(false, "SSH private key is missing for this Caddy target.", nil)
	}
	passphrase := target.Secrets["ssh_passphrase"]

	var signer ssh.Signer
	if passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(privateKey), []byte(passphrase))
	} else {
		signer, err = ssh.ParsePrivateKey([]byte(privateKey))
	}
	if err != nil {
		return finish(false, "Failed to parse SSH private key (check key format or passphrase).", map[string]string{
			"delivery_mode": CaddyDeliverySSHSFTP,
		})
	}

	hostKeyRaw, _ := optionalStringConfig(target.Config, "ssh_host_key")
	hostKeyCallback := ssh.InsecureIgnoreHostKey() // #nosec G106 -- opt-in fallback when ssh_host_key is not pinned
	hostKeyMode := "unpinned"
	if hostKeyRaw != "" {
		pinnedKey, _, _, _, parseErr := ssh.ParseAuthorizedKey([]byte(hostKeyRaw))
		if parseErr != nil {
			return finish(false, "Configured ssh_host_key is not a valid OpenSSH public key.", nil)
		}
		hostKeyCallback = ssh.FixedHostKey(pinnedKey)
		hostKeyMode = "pinned"
	}

	timeout := time.Duration(timeoutSec) * time.Second
	addr := net.JoinHostPort(host, strconv.Itoa(port))

	dialer := &net.Dialer{Timeout: timeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return finish(false, fmt.Sprintf("Failed to reach SSH host %s: %v", addr, err), map[string]string{
			"delivery_mode": CaddyDeliverySSHSFTP,
			"endpoint":      addr,
		})
	}
	_ = rawConn.SetDeadline(time.Now().Add(timeout))

	sshCfg := &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: hostKeyCallback,
		Timeout:         timeout,
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		return finish(false, fmt.Sprintf("SSH authentication or host key verification failed for %s@%s: %v", user, addr, err), map[string]string{
			"delivery_mode": CaddyDeliverySSHSFTP,
			"endpoint":      addr,
			"host_key":      hostKeyMode,
		})
	}
	client := ssh.NewClient(sshConn, chans, reqs)
	_ = client.Close()

	return finish(true, fmt.Sprintf("Authenticated via SSH to %s@%s.", user, addr), map[string]string{
		"delivery_mode": CaddyDeliverySSHSFTP,
		"endpoint":      addr,
		"host_key":      hostKeyMode,
	})
}

// RenderDesiredState deterministically renders enabled Reverse Proxy Routes assigned to this Caddy target
// into a clean Caddyfile configuration snippet.
func (p *CaddyProvider) RenderDesiredState(_ context.Context, target TargetRuntime, snapshot InventorySnapshot) (DesiredState, error) {
	rawRoutes := extractMapSlice(snapshot.Data, "routes")
	routes := make([]caddyManagedRoute, 0, len(rawRoutes))
	for _, raw := range rawRoutes {
		enabled, _ := optionalBoolConfig(raw, "enabled")
		if !enabled {
			continue
		}
		r := caddyRouteFromMap(raw)
		if r.Hostname == "" || r.Upstream == "" {
			continue
		}
		routes = append(routes, r)
	}
	sortCaddyRoutes(routes)

	customImportPath := ""
	if mode, _ := optionalStringConfig(target.Config, "delivery_mode"); mode == CaddyDeliveryAdminAPI {
		customImportPath, _ = optionalStringConfig(target.Config, "custom_import_path")
	}

	document := renderCaddyfile(target.Name, routes, customImportPath)
	resources := make([]map[string]any, 0, len(routes))
	for _, r := range routes {
		resources = append(resources, r.toMap())
	}

	checksum := computeCanonicalChecksum(map[string]any{
		"document": document,
		"routes":   routes,
	})

	return DesiredState{
		Format:    "caddyfile",
		Resources: resources,
		Document:  document,
		Checksum:  checksum,
		Metadata: map[string]any{
			"custom_import_path": customImportPath,
			"route_count":        len(routes),
		},
	}, nil
}

// InspectRemoteState inspects the currently deployed Caddy state across the configured delivery adapter.
func (p *CaddyProvider) InspectRemoteState(ctx context.Context, target TargetRuntime) (RemoteState, error) {
	mode, err := requiredStringConfig(target.Config, "delivery_mode")
	if err != nil {
		return RemoteState{}, err
	}
	switch mode {
	case CaddyDeliveryAdminAPI:
		return p.inspectAdminAPI(ctx, target)
	case CaddyDeliveryLocalFile:
		return p.inspectLocalFile(target)
	case CaddyDeliverySSHSFTP:
		return p.inspectSSH(ctx, target)
	default:
		return RemoteState{}, fmt.Errorf("%w: unsupported Caddy delivery_mode %q", ErrValidation, mode)
	}
}

// ComputePlan compares the newly rendered Caddyfile against the currently deployed managed state,
// generating both a line-by-line unified diff and route-level structured changes plus drift warnings.
func (p *CaddyProvider) ComputePlan(_ context.Context, target TargetRuntime, desired DesiredState, remote RemoteState) (PlanResult, error) {
	desiredRoutes := make([]caddyManagedRoute, 0, len(desired.Resources))
	for _, m := range desired.Resources {
		desiredRoutes = append(desiredRoutes, caddyRouteFromMap(m))
	}
	sortCaddyRoutes(desiredRoutes)

	lastAppliedDoc := normalizeLineEndings(stringFromMap(target.Scope, "last_applied_document"))
	lastAppliedRoutes := make([]caddyManagedRoute, 0)
	for _, m := range extractMapSlice(target.Scope, "last_applied") {
		lastAppliedRoutes = append(lastAppliedRoutes, caddyRouteFromMap(m))
	}
	sortCaddyRoutes(lastAppliedRoutes)

	deliveryMode, _ := optionalStringConfig(target.Config, "delivery_mode")
	remoteDoc := normalizeLineEndings(remote.Document)
	desiredDoc := normalizeLineEndings(desired.Document)

	remoteDrifted := false
	driftWarning := ""
	if driftedMeta, ok := remote.Metadata["drifted"].(bool); ok && driftedMeta {
		remoteDrifted = true
		if w, ok := remote.Metadata["drift_warning"].(string); ok && w != "" {
			driftWarning = w
		} else {
			driftWarning = "Live Caddy configuration changed externally since the last Homa apply."
		}
	} else if deliveryMode != CaddyDeliveryAdminAPI {
		if lastAppliedDoc != "" && remoteDoc != lastAppliedDoc {
			remoteDrifted = true
			driftWarning = "Remote managed Caddyfile changed externally since the last Homa apply."
		} else if lastAppliedDoc == "" && strings.TrimSpace(remoteDoc) != "" && remoteDoc != desiredDoc {
			remoteDrifted = true
			driftWarning = "Remote managed Caddyfile already contains unmanaged content that differs from Homa desired state."
		}
	}

	// Determine deployed routes for structured per-route diff reporting.
	var deployedRoutes []caddyManagedRoute
	if deliveryMode == CaddyDeliveryAdminAPI {
		if remoteDrifted {
			for _, m := range remote.Resources {
				deployedRoutes = append(deployedRoutes, caddyRouteFromMap(m))
			}
		} else {
			deployedRoutes = lastAppliedRoutes
		}
	} else {
		if strings.TrimSpace(remoteDoc) != "" {
			deployedRoutes = parseCaddySnippetRoutes(remoteDoc)
		}
	}

	lastAppliedByHost := make(map[string]caddyManagedRoute, len(lastAppliedRoutes))
	for _, r := range lastAppliedRoutes {
		lastAppliedByHost[r.Hostname] = r
	}
	deployedByHost := make(map[string]caddyManagedRoute, len(deployedRoutes))
	for _, r := range deployedRoutes {
		deployedByHost[r.Hostname] = r
	}
	desiredByHost := make(map[string]caddyManagedRoute, len(desiredRoutes))
	for _, r := range desiredRoutes {
		desiredByHost[r.Hostname] = r
	}

	changes := make([]ResourceChange, 0, len(desiredRoutes)+len(deployedRoutes))
	for _, d := range desiredRoutes {
		dep, exists := deployedByHost[d.Hostname]
		if !exists {
			_, wasApplied := lastAppliedByHost[d.Hostname]
			isDrift := remoteDrifted && wasApplied
			summary := fmt.Sprintf("Create route %s → %s (TLS: %s)", d.Hostname, d.Upstream, d.TLSMode)
			if isDrift {
				summary = fmt.Sprintf("Drift: recreate route %s → %s (TLS: %s)", d.Hostname, d.Upstream, d.TLSMode)
			}
			changes = append(changes, ResourceChange{
				Action:        ActionCreate,
				ResourceType:  "proxy_route",
				ResourceKey:   d.Hostname,
				Summary:       summary,
				After:         d.toMap(),
				ExternalDrift: isDrift,
			})
			continue
		}

		if caddyRouteEqual(dep, d) {
			changes = append(changes, ResourceChange{
				Action:       ActionNoOp,
				ResourceType: "proxy_route",
				ResourceKey:  d.Hostname,
				Summary:      fmt.Sprintf("Unchanged route %s → %s (TLS: %s)", d.Hostname, d.Upstream, d.TLSMode),
				Before:       dep.toMap(),
				After:        d.toMap(),
			})
			continue
		}

		prev, hadPrev := lastAppliedByHost[d.Hostname]
		isDrift := remoteDrifted && (!hadPrev || !caddyRouteEqual(dep, prev))
		changes = append(changes, ResourceChange{
			Action:        ActionUpdate,
			ResourceType:  "proxy_route",
			ResourceKey:   d.Hostname,
			Summary:       caddyRouteSummaryDiff(dep, d, isDrift),
			Before:        dep.toMap(),
			After:         d.toMap(),
			ExternalDrift: isDrift,
		})
	}

	for _, dep := range deployedRoutes {
		if _, stillDesired := desiredByHost[dep.Hostname]; stillDesired {
			continue
		}
		_, wasApplied := lastAppliedByHost[dep.Hostname]
		isDrift := remoteDrifted && !wasApplied
		summary := fmt.Sprintf("Delete route %s (%s)", dep.Hostname, dep.Upstream)
		if isDrift {
			summary = fmt.Sprintf("Drift: remove externally added route %s (%s)", dep.Hostname, dep.Upstream)
		}
		changes = append(changes, ResourceChange{
			Action:        ActionDelete,
			ResourceType:  "proxy_route",
			ResourceKey:   dep.Hostname,
			Summary:       summary,
			Before:        dep.toMap(),
			ExternalDrift: isDrift,
		})
	}

	// Build line-by-line unified diff between currently deployed state and newly rendered Caddyfile.
	targetLabel := strings.TrimSpace(target.Name)
	if targetLabel == "" {
		targetLabel = "caddy"
	}
	if fp, _ := optionalStringConfig(target.Config, "file_path"); fp != "" {
		targetLabel = fp
	} else if rfp, _ := optionalStringConfig(target.Config, "remote_file_path"); rfp != "" {
		targetLabel = rfp
	}
	unifiedDiff := buildUnifiedDiff("deployed ("+targetLabel+")", "desired ("+targetLabel+")", remoteDoc, desiredDoc)

	// If the rendered Caddyfile text differs from deployed state even when parsed routes look identical
	// (e.g. external drift, custom_import_path change, comments/formatting change, or empty-routes init),
	// record an explicit caddy_config change so HasChanges and Summary stay accurate.
	hasActionableRouteChange := false
	hasRouteDrift := false
	for _, ch := range changes {
		if ch.Action == ActionCreate || ch.Action == ActionUpdate || ch.Action == ActionDelete {
			hasActionableRouteChange = true
		}
		if ch.ExternalDrift {
			hasRouteDrift = true
		}
	}
	if (unifiedDiff != "" || remoteDrifted) && (!hasActionableRouteChange || (remoteDrifted && !hasRouteDrift)) {
		action := ActionUpdate
		summary := "Update rendered Caddyfile configuration"
		if remoteDrifted {
			summary = driftWarning
		} else if strings.TrimSpace(remoteDoc) == "" {
			action = ActionCreate
			summary = "Initialize managed Caddyfile snippet"
		}
		changes = append(changes, ResourceChange{
			Action:        action,
			ResourceType:  "caddy_config",
			ResourceKey:   targetLabel,
			Summary:       summary,
			ExternalDrift: remoteDrifted,
		})
	}

	sortResourceChanges(changes)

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

	hasChanges := unifiedDiff != "" || remoteDrifted || (summary.Creates+summary.Updates+summary.Deletes > 0)
	hasDrift := remoteDrifted || summary.Drifts > 0

	return PlanResult{
		Changes:          changes,
		UnifiedDiff:      unifiedDiff,
		RenderedDocument: desiredDoc,
		DriftWarning:     driftWarning,
		HasChanges:       hasChanges,
		HasDrift:         hasDrift,
		DesiredChecksum:  desired.Checksum,
		RemoteChecksum:   remote.Checksum,
		Summary:          summary,
	}, nil
}

// ApplyPlan delivers the reviewed rendered Caddyfile through the configured delivery adapter.
func (p *CaddyProvider) ApplyPlan(ctx context.Context, target TargetRuntime, plan PlanResult, emit func(ProgressEvent)) (ApplyResult, error) {
	mode, err := requiredStringConfig(target.Config, "delivery_mode")
	if err != nil {
		return ApplyResult{}, err
	}
	if plan.RenderedDocument == "" {
		return ApplyResult{}, fmt.Errorf("%w: plan is missing rendered Caddyfile document", ErrValidation)
	}

	switch mode {
	case CaddyDeliveryAdminAPI:
		return p.applyAdminAPI(ctx, target, plan, emit)
	case CaddyDeliveryLocalFile:
		return p.applyLocalFile(ctx, target, plan, emit)
	case CaddyDeliverySSHSFTP:
		return p.applySSH(ctx, target, plan, emit)
	default:
		return ApplyResult{}, fmt.Errorf("%w: unsupported Caddy delivery_mode %q", ErrValidation, mode)
	}
}

func (p *CaddyProvider) inspectAdminAPI(ctx context.Context, target TargetRuntime) (RemoteState, error) {
	adminURLRaw, err := requiredStringConfig(target.Config, "admin_url")
	if err != nil {
		return RemoteState{}, err
	}
	parsedBase, err := url.Parse(strings.TrimRight(adminURLRaw, "/"))
	if err != nil {
		return RemoteState{}, fmt.Errorf("invalid Caddy admin_url: %w", err)
	}

	skipVerify, _ := optionalBoolConfig(target.Config, "insecure_skip_verify")
	timeoutSec, _ := optionalTimeoutConfig(target.Config, "timeout_seconds")
	token := strings.TrimSpace(target.Secrets["admin_api_token"])

	endpoint := *parsedBase
	endpoint.Path = strings.TrimRight(parsedBase.Path, "/") + "/config/"

	client := buildHTTPClient(p.baseClient, time.Duration(timeoutSec)*time.Second, skipVerify)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return RemoteState{}, fmt.Errorf("construct Caddy Admin API request: %s", sanitizeHTTPError(err, token))
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return RemoteState{}, fmt.Errorf("reach Caddy Admin API at %s: %s", parsedBase.Host, sanitizeHTTPError(err, token))
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxCaddyAPIResponseBytes))
	if err != nil {
		return RemoteState{}, fmt.Errorf("read Caddy Admin API /config/ response: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return RemoteState{}, fmt.Errorf("caddy Admin API rejected authentication (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return RemoteState{}, fmt.Errorf("caddy Admin API /config/ returned HTTP %d", resp.StatusCode)
	}

	var configDoc any
	if err := json.Unmarshal(bodyBytes, &configDoc); err != nil {
		return RemoteState{}, fmt.Errorf("caddy Admin API /config/ returned invalid JSON: %w", err)
	}

	checksum := computeCanonicalChecksum(configDoc)
	lastAppliedDoc := normalizeLineEndings(stringFromMap(target.Scope, "last_applied_document"))
	lastAppliedRemoteChecksum := strings.TrimSpace(stringFromMap(target.Scope, "last_applied_remote_checksum"))

	now := time.Now().UTC()
	meta := map[string]any{
		"delivery_mode": CaddyDeliveryAdminAPI,
		"endpoint":      parsedBase.Host,
	}

	var doc string
	var resources []map[string]any
	if lastAppliedDoc != "" && lastAppliedRemoteChecksum != "" {
		if checksum == lastAppliedRemoteChecksum {
			doc = lastAppliedDoc
			meta["drifted"] = false
		} else {
			doc = summarizeCaddyJSONConfig(configDoc)
			meta["drifted"] = true
			meta["drift_warning"] = fmt.Sprintf("Live Caddy Admin API configuration at %s changed externally since the last Homa apply.", parsedBase.Host)
			if rootMap, ok := configDoc.(map[string]any); ok {
				for _, r := range extractRoutesFromCaddyJSON(rootMap) {
					resources = append(resources, r.toMap())
				}
			}
		}
	} else if rootMap, ok := configDoc.(map[string]any); ok {
		liveRoutes := extractRoutesFromCaddyJSON(rootMap)
		if len(liveRoutes) > 0 {
			doc = summarizeCaddyJSONConfig(configDoc)
			for _, r := range liveRoutes {
				resources = append(resources, r.toMap())
			}
			meta["drifted"] = true
			meta["drift_warning"] = fmt.Sprintf("Caddy Admin API at %s already serves %d unmanaged route(s); applying will replace live config unless imported via custom_import_path.", parsedBase.Host, len(liveRoutes))
		}
	}

	return RemoteState{
		Format:    "caddyfile",
		Resources: resources,
		Document:  doc,
		Checksum:  checksum,
		FetchedAt: now,
		Metadata:  meta,
	}, nil
}

func (p *CaddyProvider) applyAdminAPI(ctx context.Context, target TargetRuntime, plan PlanResult, emit func(ProgressEvent)) (ApplyResult, error) {
	adminURLRaw, err := requiredStringConfig(target.Config, "admin_url")
	if err != nil {
		return ApplyResult{}, err
	}
	parsedBase, err := url.Parse(strings.TrimRight(adminURLRaw, "/"))
	if err != nil {
		return ApplyResult{}, fmt.Errorf("invalid Caddy admin_url: %w", err)
	}

	skipVerify, _ := optionalBoolConfig(target.Config, "insecure_skip_verify")
	timeoutSec, _ := optionalTimeoutConfig(target.Config, "timeout_seconds")
	token := strings.TrimSpace(target.Secrets["admin_api_token"])

	endpoint := *parsedBase
	endpoint.Path = strings.TrimRight(parsedBase.Path, "/") + "/load"

	actionable := actionablePlanChanges(plan.Changes)
	result := ApplyResult{Changes: make([]ResourceChange, 0, len(actionable))}

	emitProgress(emit, "info", parsedBase.Host, fmt.Sprintf("Pushing rendered Caddyfile (%d bytes) to Caddy Admin API %s/load...", len(plan.RenderedDocument), parsedBase.Host), 0, 2)

	client := buildHTTPClient(p.baseClient, time.Duration(timeoutSec)*time.Second, skipVerify)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), strings.NewReader(plan.RenderedDocument))
	if err != nil {
		result.Failed = 1
		return result, fmt.Errorf("construct Caddy Admin API /load request: %s", sanitizeHTTPError(err, token))
	}
	req.Header.Set("Content-Type", "text/caddyfile")
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		result.Failed = 1
		msg := fmt.Sprintf("Failed to push configuration to Caddy Admin API %s: %s", parsedBase.Host, sanitizeHTTPError(err, token))
		emitProgress(emit, "error", parsedBase.Host, msg, 1, 2)
		return result, fmt.Errorf("%s", msg)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxTestResponseBytes))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		result.Failed = 1
		msg := fmt.Sprintf("Caddy Admin API rejected authentication on /load (HTTP %d).", resp.StatusCode)
		emitProgress(emit, "error", parsedBase.Host, msg, 1, 2)
		return result, fmt.Errorf("%s", msg)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		result.Failed = 1
		detail := extractCaddyAPIError(bodyBytes)
		msg := fmt.Sprintf("Caddy Admin API /load failed (HTTP %d)", resp.StatusCode)
		if detail != "" {
			msg = fmt.Sprintf("%s: %s", msg, detail)
		}
		emitProgress(emit, "error", parsedBase.Host, msg, 1, 2)
		return result, fmt.Errorf("%s", msg)
	}

	result.Applied = max(1, len(actionable))
	result.Changes = actionable
	emitProgress(emit, "info", parsedBase.Host, fmt.Sprintf("Caddy Admin API validated and loaded configuration cleanly (%d changes).", result.Applied), 2, 2)
	return result, nil
}

func extractCaddyAPIError(body []byte) string {
	var errObj struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &errObj); err == nil && strings.TrimSpace(errObj.Error) != "" {
		return strings.TrimSpace(errObj.Error)
	}
	return strings.TrimSpace(string(body))
}

func actionablePlanChanges(changes []ResourceChange) []ResourceChange {
	out := make([]ResourceChange, 0, len(changes))
	for _, ch := range changes {
		if ch.Action == ActionCreate || ch.Action == ActionUpdate || ch.Action == ActionDelete {
			out = append(out, ch)
		}
	}
	return out
}

func emitProgress(emit func(ProgressEvent), level, resourceKey, msg string, completed, total int) {
	if emit == nil {
		return
	}
	emit(ProgressEvent{
		Timestamp:   time.Now().UTC(),
		Level:       level,
		ResourceKey: resourceKey,
		Message:     msg,
		Completed:   completed,
		Total:       total,
	})
}
