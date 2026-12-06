package discovery

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"sync"
	"time"
)

const (
	// ProviderTypePureGoActive identifies the built-in zero-binary pure-Go active network scanner.
	ProviderTypePureGoActive = "pure_go_active"

	// JobTypeNetworkScan is the background job type registered with jobs.Runner for discovery scans.
	JobTypeNetworkScan = "network_scan"

	// DiscoveryModeARPICMP indicates privileged ARP/ICMP host discovery is active.
	DiscoveryModeARPICMP = "arp_icmp"
	// DiscoveryModeARP indicates privileged ARP host discovery is active.
	DiscoveryModeARP = "arp"
	// DiscoveryModeICMP indicates privileged ICMP echo host discovery is active.
	DiscoveryModeICMP = "icmp"
	// DiscoveryModeTCPConnect indicates unprivileged concurrent TCP connect fallback is active.
	DiscoveryModeTCPConnect = "tcp_connect"

	// DefaultConcurrency is the default worker count for concurrent host/port probing.
	DefaultConcurrency = 64
	// MaxConcurrency caps concurrent network probes to protect homelab routers and container fds.
	MaxConcurrency = 512
	// DefaultTimeoutMs is the default per-probe timeout in milliseconds.
	DefaultTimeoutMs = 1500
	// MinTimeoutMs is the minimum allowed per-probe timeout in milliseconds.
	MinTimeoutMs = 100
	// MaxTimeoutMs is the maximum allowed per-probe timeout in milliseconds.
	MaxTimeoutMs = 15000
	// MaxScanHosts caps total expanded host addresses per scan run.
	MaxScanHosts = 4096
)

var (
	// ErrNotFound indicates a scan profile or scan run does not exist.
	ErrNotFound = errors.New("discovery resource not found")
	// ErrConflict indicates a unique constraint violation (such as duplicate profile name).
	ErrConflict = errors.New("discovery resource conflict")
	// ErrValidation indicates invalid caller-supplied scan configuration.
	ErrValidation = errors.New("validation failed")
	// ErrJobOverlap indicates a scan for the same profile is already queued or running.
	ErrJobOverlap = errors.New("a scan is already queued or running for this profile")
	// ErrProfileDisabled indicates a manual scan was requested on a disabled profile.
	ErrProfileDisabled = errors.New("scan profile is disabled")
	// ErrProviderAlreadyRegistered indicates a duplicate discovery provider registration.
	ErrProviderAlreadyRegistered = errors.New("discovery provider already registered")
	// ErrPermissionDenied indicates CAP_NET_RAW / raw socket privileges are unavailable.
	ErrPermissionDenied = errors.New("raw socket permission denied")
)

// DefaultHomelabPorts is the curated default port set covering common homelab infrastructure and apps.
var DefaultHomelabPorts = []int{
	22,   // SSH
	53,   // DNS
	80,   // HTTP
	443,  // HTTPS
	2019, // Caddy Admin API
	3000, // Grafana / Gitea / AdGuard
	5380, // Technitium DNS Web UI
	8000, // Portainer / Homelab web UIs
	8006, // Proxmox VE
	8080, // Common HTTP / Traefik / UniFi
	8096, // Jellyfin
	8123, // Home Assistant
	8443, // Alt HTTPS / UniFi
	9000, // Portainer HTTP
	9443, // Portainer HTTPS
}

// PortPreset describes a reusable named port list exposed to the Scan UI.
type PortPreset struct {
	ID          string `json:"id" doc:"Machine-readable preset identifier"`
	Label       string `json:"label" doc:"Human-readable preset label"`
	Description string `json:"description" doc:"Summary of services covered by this preset"`
	Ports       []int  `json:"ports" doc:"Sorted TCP ports included in the preset"`
}

// DefaultPortPresets returns curated port sets for common homelab scanning profiles.
func DefaultPortPresets() []PortPreset {
	homelab := make([]int, len(DefaultHomelabPorts))
	copy(homelab, DefaultHomelabPorts)
	return []PortPreset{
		{
			ID:          "homelab_default",
			Label:       "Homelab Default",
			Description: "Common SSH, DNS, HTTP/HTTPS, Proxmox, Home Assistant, Grafana, Jellyfin, Technitium, Portainer, and Caddy ports.",
			Ports:       homelab,
		},
		{
			ID:          "web_apps",
			Label:       "Web & Reverse Proxies",
			Description: "HTTP, HTTPS, and common homelab web dashboard ports.",
			Ports:       []int{80, 443, 2019, 3000, 5380, 8000, 8006, 8080, 8096, 8123, 8443, 9000, 9443},
		},
		{
			ID:          "infrastructure",
			Label:       "Core Infrastructure",
			Description: "SSH, DNS, web UIs, SNMP/monitoring, and hypervisor management ports.",
			Ports:       []int{22, 53, 80, 443, 2019, 5380, 8006, 9090, 9100},
		},
	}
}

// ScanProviderDescriptor summarizes metadata and capabilities for a compiled-in Discovery Provider.
type ScanProviderDescriptor struct {
	Type               string       `json:"type" doc:"Unique discovery provider identifier"`
	DisplayName        string       `json:"display_name" doc:"Human-readable provider name"`
	Description        string       `json:"description" doc:"Summary of how this provider discovers assets"`
	Capabilities       []string     `json:"capabilities" doc:"Supported discovery capabilities"`
	DefaultPorts       []int        `json:"default_ports" doc:"Default TCP port set for this provider"`
	DefaultConcurrency int          `json:"default_concurrency" doc:"Default worker concurrency"`
	DefaultTimeoutMs   int          `json:"default_timeout_ms" doc:"Default per-probe timeout in milliseconds"`
	PortPresets        []PortPreset `json:"port_presets" doc:"Curated port presets offered in the UI"`
}

// ScanTargetHost associates a single IP address to scan with its originating subnet or CIDR.
type ScanTargetHost struct {
	IP         netip.Addr
	SubnetID   *string
	SubnetName string
	CIDR       string
}

// ScanRequest carries normalized scan targets and execution parameters to a Discovery Provider.
type ScanRequest struct {
	ProfileID   string
	ProfileName string
	ScanRunID   string
	Hosts       []ScanTargetHost
	CIDRs       []string
	Ports       []int
	ICMPPing    bool
	Concurrency int
	Timeout     time.Duration
}

// TLSInfo captures certificate metadata and SANs extracted from a TLS listener.
type TLSInfo struct {
	SubjectCN  string     `json:"subject_cn,omitempty" doc:"Certificate subject Common Name"`
	Issuer     string     `json:"issuer,omitempty" doc:"Certificate issuer Common Name or Organization"`
	SANs       []string   `json:"sans,omitempty" doc:"DNS and IP Subject Alternative Names"`
	NotAfter   *time.Time `json:"not_after,omitempty" doc:"Certificate expiration timestamp (UTC)"`
	SelfSigned bool       `json:"self_signed" doc:"True when certificate subject matches issuer"`
}

// HTTPInfo captures response headers, HTML title, and favicon hash from an HTTP/HTTPS service.
type HTTPInfo struct {
	StatusCode  int               `json:"status_code,omitempty" doc:"HTTP response status code"`
	Server      string            `json:"server,omitempty" doc:"HTTP Server response header"`
	Title       string            `json:"title,omitempty" doc:"Extracted HTML <title> text"`
	ContentType string            `json:"content_type,omitempty" doc:"HTTP Content-Type response header"`
	Location    string            `json:"location,omitempty" doc:"Redirect Location header if present"`
	FaviconHash string            `json:"favicon_hash,omitempty" doc:"SHA-256 fingerprint of fetched favicon bytes"`
	Headers     map[string]string `json:"headers,omitempty" doc:"Selected fingerprinting response headers"`
}

// AppFingerprint captures a matched homelab application signature on an open port.
type AppFingerprint struct {
	AppType    string   `json:"app_type" doc:"Canonical application slug (e.g. proxmox, grafana, jellyfin)"`
	AppName    string   `json:"app_name" doc:"Human-readable application display name"`
	Confidence string   `json:"confidence" doc:"Match confidence (high, medium, low)"`
	Evidence   []string `json:"evidence,omitempty" doc:"Signals that matched this application signature"`
	Version    string   `json:"version,omitempty" doc:"Detected application version, if available"`
}

// DiscoveredPort captures an open port along with any TLS, HTTP, banner, and application fingerprint metadata.
type DiscoveredPort struct {
	Port           int             `json:"port" doc:"Open TCP port number"`
	Protocol       string          `json:"protocol" doc:"Transport protocol (tcp)"`
	ServiceName    string          `json:"service_name,omitempty" doc:"Well-known or detected protocol name"`
	Scheme         string          `json:"scheme,omitempty" doc:"Application URL scheme (http or https)"`
	URL            string          `json:"url,omitempty" doc:"Constructed service URL when HTTP/HTTPS was detected"`
	Banner         string          `json:"banner,omitempty" doc:"Optional short TCP service banner (e.g. SSH)"`
	TLS            *TLSInfo        `json:"tls,omitempty" doc:"Extracted TLS certificate details and SANs"`
	HTTP           *HTTPInfo       `json:"http,omitempty" doc:"Extracted HTTP headers, HTML title, and favicon hash"`
	AppFingerprint *AppFingerprint `json:"app_fingerprint,omitempty" doc:"Matched homelab application fingerprint"`
}

// ScanFinding is the normalized discovery finding contract shared across all Discovery Providers
// (pure-Go active scanner, future Docker/Proxmox collectors, and remote VLAN agents).
type ScanFinding struct {
	ID                 string           `json:"id" doc:"Unique persisted finding identifier"`
	ScanRunID          string           `json:"scan_run_id" doc:"Parent scan run identifier"`
	ProfileID          string           `json:"profile_id" doc:"Parent scan profile identifier"`
	ProviderType       string           `json:"provider_type" doc:"Discovery provider that emitted this finding"`
	SubnetID           *string          `json:"subnet_id,omitempty" doc:"Linked inventory subnet ID when target came from an inventory subnet"`
	IPAddress          string           `json:"ip_address" doc:"Discovered host IP address"`
	MACAddress         string           `json:"mac_address,omitempty" doc:"Normalized lowercase MAC address when observed"`
	Hostnames          []string         `json:"hostnames" doc:"Deduplicated hostnames from reverse DNS, mDNS, and TLS SANs"`
	ReverseDNS         string           `json:"reverse_dns,omitempty" doc:"Primary reverse DNS PTR hostname"`
	MDNSHostname       string           `json:"mdns_hostname,omitempty" doc:"Hostname resolved via mDNS (.local)"`
	DiscoveryMethod    string           `json:"discovery_method" doc:"How the host was confirmed alive (arp, icmp, arp_icmp, tcp_connect)"`
	RTTMs              *int64           `json:"rtt_ms,omitempty" doc:"Observed probe round-trip time in milliseconds"`
	OpenPorts          []DiscoveredPort `json:"open_ports" doc:"Open TCP ports and application fingerprints detected on this host"`
	TLSSANs            []string         `json:"tls_sans" doc:"Deduplicated TLS certificate SANs observed across open ports"`
	PrimaryApp         string           `json:"primary_app,omitempty" doc:"Best fingerprinted application name on this host"`
	FingerprintSummary string           `json:"fingerprint_summary,omitempty" doc:"Concise human-readable summary of detected services/apps"`
	DiscoveredAt       time.Time        `json:"discovered_at" doc:"UTC timestamp when the host finding was recorded"`
}

// ScanProgress carries real-time host/port progress counters, log entries, and optional findings.
type ScanProgress struct {
	Phase               string
	DiscoveryMode       string
	DiscoveryModeReason string
	HostsTotal          int
	HostsChecked        int
	LiveHosts           int
	PortsTotal          int
	PortsChecked        int
	OpenPorts           int
	Completed           int
	Total               int
	Level               string
	Message             string
	Fields              map[string]any
	Finding             *ScanFinding
}

// ScanResult summarizes a completed provider scan execution.
type ScanResult struct {
	DiscoveryMode       string
	DiscoveryModeReason string
	HostsTotal          int
	HostsChecked        int
	LiveHosts           int
	PortsTotal          int
	PortsChecked        int
	OpenPorts           int
	Findings            []ScanFinding
}

// Provider is the compiled-in Discovery Provider contract implemented by the pure-Go active
// scanner and future API collectors (Docker, Proxmox) or remote VLAN agents.
type Provider interface {
	Descriptor() ScanProviderDescriptor
	Scan(ctx context.Context, req ScanRequest, emit func(ScanProgress)) (ScanResult, error)
}

// Registry maintains the compiled-in catalog of Discovery Providers.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]Provider
}

// NewRegistry creates an empty Discovery Provider registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[string]Provider),
	}
}

// DefaultRegistry builds a Registry populated with Homa's built-in pure-Go active scanner.
func DefaultRegistry(prober NetProber) *Registry {
	reg := NewRegistry()
	_ = reg.Register(NewPureGoActiveProvider(prober))
	return reg
}

// Register adds a Discovery Provider to the registry, rejecting duplicate provider types.
func (r *Registry) Register(p Provider) error {
	if p == nil {
		return errors.New("discovery provider cannot be nil")
	}
	desc := p.Descriptor()
	if desc.Type == "" {
		return errors.New("discovery provider type cannot be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.providers[desc.Type]; exists {
		return fmt.Errorf("%w: %s", ErrProviderAlreadyRegistered, desc.Type)
	}
	r.providers[desc.Type] = p
	return nil
}

// Get retrieves a registered Discovery Provider by its type identifier.
func (r *Registry) Get(providerType string) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[providerType]
	return p, ok
}

// List returns descriptors for all registered Discovery Providers sorted deterministically by type.
func (r *Registry) List() []ScanProviderDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()

	types := make([]string, 0, len(r.providers))
	for t := range r.providers {
		types = append(types, t)
	}
	sort.Strings(types)

	out := make([]ScanProviderDescriptor, 0, len(types))
	for _, t := range types {
		out = append(out, r.providers[t].Descriptor())
	}
	return out
}
