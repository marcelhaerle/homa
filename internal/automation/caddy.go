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

	defaultSSHPort = 22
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

// RenderDesiredState implements DesiredStateRenderer (full Caddy rendering arrives in Ticket 11).
func (p *CaddyProvider) RenderDesiredState(_ context.Context, _ TargetRuntime, _ InventorySnapshot) (DesiredState, error) {
	return DesiredState{}, ErrNotImplemented
}

// InspectRemoteState implements RemoteStateInspector (full Caddy inspection arrives in Ticket 11).
func (p *CaddyProvider) InspectRemoteState(_ context.Context, _ TargetRuntime) (RemoteState, error) {
	return RemoteState{}, ErrNotImplemented
}

// ComputePlan implements PlanCalculator (full Caddy diffing arrives in Ticket 11).
func (p *CaddyProvider) ComputePlan(_ context.Context, _ TargetRuntime, _ DesiredState, _ RemoteState) (PlanResult, error) {
	return PlanResult{}, ErrNotImplemented
}

// ApplyPlan implements ApplyExecutor (full Caddy delivery arrives in Ticket 11).
func (p *CaddyProvider) ApplyPlan(_ context.Context, _ TargetRuntime, _ PlanResult, _ func(ProgressEvent)) (ApplyResult, error) {
	return ApplyResult{}, ErrNotImplemented
}
