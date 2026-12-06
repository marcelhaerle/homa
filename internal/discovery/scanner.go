package discovery

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// PureGoActiveProvider implements Discovery Provider using zero external binaries:
// ARP/ICMP host discovery with automatic fallback to concurrent TCP connect probes,
// concurrent port scanning, reverse DNS / mDNS lookup, TLS SAN inspection, and HTTP app fingerprinting.
type PureGoActiveProvider struct {
	prober NetProber
}

// NewPureGoActiveProvider constructs the built-in pure-Go active scanner provider.
func NewPureGoActiveProvider(prober NetProber) *PureGoActiveProvider {
	if prober == nil {
		prober = NewRealNetProber()
	}
	return &PureGoActiveProvider{prober: prober}
}

// Descriptor returns metadata, capabilities, and default port presets for the pure-Go active scanner.
func (p *PureGoActiveProvider) Descriptor() ScanProviderDescriptor {
	ports := make([]int, len(DefaultHomelabPorts))
	copy(ports, DefaultHomelabPorts)
	return ScanProviderDescriptor{
		Type:        ProviderTypePureGoActive,
		DisplayName: "Pure-Go Active Scanner",
		Description: "Zero-binary active network scanner with configurable ICMP Ping host discovery (privileged raw and unprivileged datagram sockets for IPv4/IPv6) with local ARP enrichment, optional TCP port scanning and fallback, reverse DNS/mDNS, TLS SAN inspection, and homelab application fingerprinting.",
		Capabilities: []string{
			"host_discovery",
			"configurable_icmp_ping",
			"unprivileged_icmp_ping",
			"arp_icmp_with_tcp_fallback",
			"optional_port_scan",
			"port_scan",
			"reverse_dns",
			"mdns",
			"tls_san_inspection",
			"http_app_fingerprinting",
		},
		DefaultPorts:       ports,
		DefaultConcurrency: DefaultConcurrency,
		DefaultTimeoutMs:   DefaultTimeoutMs,
		PortPresets:        DefaultPortPresets(),
	}
}

type discoveredHostState struct {
	target       ScanTargetHost
	mac          string
	method       string
	rttMs        *int64
	openPorts    []int
	portsScanned bool
}

type icmpDiscoveryPlan struct {
	mode          string
	reason        string
	level         string
	useICMP       bool
	useRawIPv4    bool
	useUnprivIPv4 bool
	useUnprivIPv6 bool
}

func (p *PureGoActiveProvider) planICMPDiscovery(ctx context.Context, icmpPing bool, ipv4Count, ipv6Count int, ports []int) (icmpDiscoveryPlan, error) {
	if !icmpPing {
		return icmpDiscoveryPlan{
			mode:   DiscoveryModeTCPConnect,
			reason: "ICMP Ping disabled on scan profile; discovering hosts via TCP connect across configured ports",
			level:  "info",
		}, nil
	}

	rawMode, rawReason, rawOK := p.prober.CheckRawPrivileges(ctx)
	if rawOK {
		if ipv4Count == 0 && ipv6Count > 0 {
			_, unprivIPv6OK, unprivReason := p.prober.CheckUnprivilegedICMP(ctx)
			if unprivIPv6OK {
				reason := unprivReason
				if reason == "" {
					reason = "Unprivileged datagram ICMP (SOCK_DGRAM) available for IPv6; using ICMPv6 host discovery"
				}
				return icmpDiscoveryPlan{
					mode:          DiscoveryModeICMP,
					reason:        reason,
					level:         "info",
					useICMP:       true,
					useUnprivIPv6: true,
				}, nil
			}
			if len(ports) == 0 {
				return icmpDiscoveryPlan{}, pingOnlyICMPPermissionError(unprivReason)
			}
			return icmpDiscoveryPlan{
				mode:   DiscoveryModeTCPConnect,
				reason: fmt.Sprintf("Unprivileged ICMPv6 unavailable (%s); falling back to concurrent TCP connect discovery", unprivReason),
				level:  "warn",
			}, nil
		}

		unprivIPv6OK := false
		if ipv6Count > 0 {
			_, unprivIPv6OK, _ = p.prober.CheckUnprivilegedICMP(ctx)
		}
		mode := rawMode
		if mode == "" {
			mode = DiscoveryModeARPICMP
		}
		return icmpDiscoveryPlan{
			mode:          mode,
			reason:        rawReason,
			level:         "info",
			useICMP:       true,
			useRawIPv4:    true,
			useUnprivIPv6: unprivIPv6OK,
		}, nil
	}

	unprivIPv4OK, unprivIPv6OK, unprivReason := p.prober.CheckUnprivilegedICMP(ctx)
	hostsTotal := ipv4Count + ipv6Count
	unprivUsable := (hostsTotal == 0 && (unprivIPv4OK || unprivIPv6OK)) ||
		(ipv4Count > 0 && unprivIPv4OK) ||
		(ipv6Count > 0 && unprivIPv6OK)

	if unprivUsable {
		reason := unprivReason
		if reason == "" {
			reason = "Unprivileged datagram ICMP (SOCK_DGRAM) available; using ICMP host discovery with local ARP enrichment"
		}
		return icmpDiscoveryPlan{
			mode:          DiscoveryModeICMP,
			reason:        reason,
			level:         "info",
			useICMP:       true,
			useUnprivIPv4: unprivIPv4OK,
			useUnprivIPv6: unprivIPv6OK,
		}, nil
	}

	combinedReason := combineICMPUnavailableReason(rawReason, unprivReason)
	if len(ports) == 0 {
		return icmpDiscoveryPlan{}, pingOnlyICMPPermissionError(combinedReason)
	}
	return icmpDiscoveryPlan{
		mode:   DiscoveryModeTCPConnect,
		reason: combinedReason,
		level:  "warn",
	}, nil
}

// Scan executes host discovery, port scanning, hostname/TLS/HTTP inspection, and application fingerprinting.
func (p *PureGoActiveProvider) Scan(ctx context.Context, req ScanRequest, emit func(ScanProgress)) (ScanResult, error) {
	if emit == nil {
		emit = func(ScanProgress) {}
	}

	concurrency := req.Concurrency
	if concurrency < 1 {
		concurrency = DefaultConcurrency
	}
	if concurrency > MaxConcurrency {
		concurrency = MaxConcurrency
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = time.Duration(DefaultTimeoutMs) * time.Millisecond
	}

	ports := normalizePorts(req.Ports)

	hostsTotal := len(req.Hosts)
	portsTotalEstimate := hostsTotal * len(ports)

	if err := validateDiscoveryMethods(req.ICMPPing, ports); err != nil {
		return ScanResult{}, err
	}

	ipv4Targets := make([]ScanTargetHost, 0, hostsTotal)
	ipv6Targets := make([]ScanTargetHost, 0)
	for _, h := range req.Hosts {
		if h.IP.Unmap().Is6() {
			ipv6Targets = append(ipv6Targets, h)
		} else {
			ipv4Targets = append(ipv4Targets, h)
		}
	}

	plan, err := p.planICMPDiscovery(ctx, req.ICMPPing, len(ipv4Targets), len(ipv6Targets), ports)
	if err != nil {
		return ScanResult{}, err
	}
	mode := plan.mode
	modeReason := plan.reason
	level := plan.level
	useICMP := plan.useICMP
	useRawIPv4 := plan.useRawIPv4
	useUnprivIPv4 := plan.useUnprivIPv4
	useUnprivIPv6 := plan.useUnprivIPv6
	startMsg := fmt.Sprintf("Active discovery mode: %s (%s). Scanning %d hosts across %d ports.", mode, modeReason, hostsTotal, len(ports))
	if len(ports) == 0 {
		startMsg = fmt.Sprintf("Active discovery mode: %s (%s). Scanning %d hosts (ping-only, no TCP port scan).", mode, modeReason, hostsTotal)
	}
	emit(ScanProgress{
		Phase:               "host_discovery",
		DiscoveryMode:       mode,
		DiscoveryModeReason: modeReason,
		HostsTotal:          hostsTotal,
		PortsTotal:          portsTotalEstimate,
		Completed:           0,
		Total:               max(hostsTotal, 1),
		Level:               level,
		Message:             startMsg,
		Fields: map[string]any{
			"phase":                 "host_discovery",
			"discovery_mode":        mode,
			"discovery_mode_reason": modeReason,
			"hosts_total":           hostsTotal,
			"ports_count":           len(ports),
		},
	})

	if hostsTotal == 0 {
		return ScanResult{
			DiscoveryMode:       mode,
			DiscoveryModeReason: modeReason,
			Findings:            []ScanFinding{},
		}, nil
	}

	var (
		liveHosts     []*discoveredHostState
		hostsChecked  atomic.Int64
		liveCount     atomic.Int64
		portsChecked  atomic.Int64
		openPortCount atomic.Int64
		fallbackToTCP atomic.Bool
	)

	if useICMP {
		// Phase 1a: ICMP host discovery (privileged raw IPv4 and/or unprivileged SOCK_DGRAM IPv4/IPv6)
		// with local ARP cache enrichment and L2 ARP fallback for IPv4 targets.
		liveMap := make(map[netip.Addr]*discoveredHostState)
		var liveMu sync.Mutex

		type icmpProbeJob struct {
			target       ScanTargetHost
			unprivileged bool
		}
		icmpJobs := make([]icmpProbeJob, 0, hostsTotal)
		tcpFallbackTargets := make([]ScanTargetHost, 0)

		for _, h := range ipv4Targets {
			switch {
			case useRawIPv4:
				icmpJobs = append(icmpJobs, icmpProbeJob{target: h, unprivileged: false})
			case useUnprivIPv4:
				icmpJobs = append(icmpJobs, icmpProbeJob{target: h, unprivileged: true})
			default:
				tcpFallbackTargets = append(tcpFallbackTargets, h)
			}
		}
		for _, h := range ipv6Targets {
			if useUnprivIPv6 {
				icmpJobs = append(icmpJobs, icmpProbeJob{target: h, unprivileged: true})
			} else {
				tcpFallbackTargets = append(tcpFallbackTargets, h)
			}
		}

		jobsCh := make(chan icmpProbeJob, len(icmpJobs))
		for _, job := range icmpJobs {
			jobsCh <- job
		}
		close(jobsCh)

		var (
			ipv6FallbackMu sync.Mutex
			ipv6EPERM      bool
		)
		workers := min(concurrency, max(len(icmpJobs), 1))
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range jobsCh {
					if ctx.Err() != nil {
						return
					}
					var (
						res HostProbeResult
						err error
					)
					if job.unprivileged {
						res, err = p.prober.ProbeHostUnprivilegedICMP(ctx, job.target.IP, timeout)
					} else {
						res, err = p.prober.ProbeHostRaw(ctx, job.target.IP, timeout)
					}
					if errors.Is(err, ErrPermissionDenied) {
						if useRawIPv4 && job.unprivileged && job.target.IP.Unmap().Is6() {
							// Raw IPv4 succeeded, but unprivileged ICMPv6 returned EPERM mid-scan;
							// fall back IPv6 targets to TCP connect without aborting IPv4 raw ICMP.
							ipv6FallbackMu.Lock()
							ipv6EPERM = true
							ipv6FallbackMu.Unlock()
							continue
						}
						fallbackToTCP.Store(true)
						return
					}
					checked := int(hostsChecked.Add(1))
					if err == nil {
						if alive, mac, method, rttPtr := p.resolveICMPProbeResult(ctx, job.target.IP, res, mode); alive {
							liveMu.Lock()
							liveMap[job.target.IP] = &discoveredHostState{
								target: job.target,
								mac:    mac,
								method: method,
								rttMs:  rttPtr,
							}
							liveMu.Unlock()
							liveCount.Add(1)
						}
					}
					if shouldEmitProgress(checked, hostsTotal) {
						lc := int(liveCount.Load())
						emit(ScanProgress{
							Phase:               "host_discovery",
							DiscoveryMode:       mode,
							DiscoveryModeReason: modeReason,
							HostsTotal:          hostsTotal,
							HostsChecked:        checked,
							LiveHosts:           lc,
							PortsTotal:          portsTotalEstimate,
							Completed:           checked,
							Total:               hostsTotal,
							Level:               "debug",
							Message:             fmt.Sprintf("Host discovery progress: %d/%d hosts probed (%d live).", checked, hostsTotal, lc),
							Fields: map[string]any{
								"phase": "host_discovery",
							},
						})
					}
				}
			}()
		}
		wg.Wait()

		if ipv6EPERM {
			for _, h := range ipv6Targets {
				liveMu.Lock()
				_, alreadyFound := liveMap[h.IP]
				liveMu.Unlock()
				if !alreadyFound {
					tcpFallbackTargets = append(tcpFallbackTargets, h)
				}
			}
		}

		// Probe any targets whose address family lacked ICMP capability via TCP connect if ports are configured.
		if !fallbackToTCP.Load() && len(tcpFallbackTargets) > 0 && ctx.Err() == nil {
			for _, target := range tcpFallbackTargets {
				if ctx.Err() != nil {
					break
				}
				for _, port := range ports {
					start := time.Now()
					conn, dialErr := p.prober.DialTCP(ctx, target.IP, port, timeout)
					portsChecked.Add(1)
					if dialErr == nil {
						_ = conn.Close()
						openPortCount.Add(1)
						rttMs := time.Since(start).Milliseconds()
						liveMu.Lock()
						st, exists := liveMap[target.IP]
						if !exists {
							rttCopy := rttMs
							st = &discoveredHostState{
								target:       target,
								method:       DiscoveryModeTCPConnect,
								rttMs:        &rttCopy,
								portsScanned: true,
							}
							liveMap[target.IP] = st
							liveCount.Add(1)
						}
						st.openPorts = append(st.openPorts, port)
						liveMu.Unlock()
					}
				}
				hostsChecked.Add(1)
			}
		}

		if ctx.Err() != nil {
			return ScanResult{}, ctx.Err()
		}

		if fallbackToTCP.Load() {
			if len(ports) == 0 {
				return ScanResult{}, pingOnlyICMPPermissionError("ICMP socket probe returned permission denied")
			}
			useICMP = false
			mode = DiscoveryModeTCPConnect
			modeReason = "ICMP socket probe returned permission denied during scan; fell back automatically to concurrent TCP connect discovery"
			hostsChecked.Store(0)
			liveCount.Store(0)
			emit(ScanProgress{
				Phase:               "host_discovery",
				DiscoveryMode:       mode,
				DiscoveryModeReason: modeReason,
				HostsTotal:          hostsTotal,
				PortsTotal:          portsTotalEstimate,
				Completed:           0,
				Total:               hostsTotal,
				Level:               "warn",
				Message:             modeReason,
				Fields: map[string]any{
					"phase":          "host_discovery",
					"discovery_mode": mode,
				},
			})
		} else {
			liveHosts = make([]*discoveredHostState, 0, len(liveMap))
			for _, st := range liveMap {
				liveHosts = append(liveHosts, st)
			}
		}
	}

	if !useICMP {
		// Unprivileged TCP connect host discovery + port scan in a single concurrent pass.
		type portProbeJob struct {
			hostIdx int
			target  ScanTargetHost
			port    int
		}

		totalPortProbes := hostsTotal * len(ports)
		portsTotalEstimate = totalPortProbes
		stateByIdx := make([]*discoveredHostState, hostsTotal)
		remainingByHost := make([]atomic.Int64, hostsTotal)
		for i := range remainingByHost {
			remainingByHost[i].Store(int64(len(ports)))
		}
		var stateMu sync.Mutex

		probeCh := make(chan portProbeJob, min(totalPortProbes, concurrency*4))
		go func() {
			defer close(probeCh)
			for i, target := range req.Hosts {
				for _, port := range ports {
					select {
					case <-ctx.Done():
						return
					case probeCh <- portProbeJob{hostIdx: i, target: target, port: port}:
					}
				}
			}
		}()

		workers := min(concurrency, max(totalPortProbes, 1))
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range probeCh {
					if ctx.Err() != nil {
						return
					}
					start := time.Now()
					conn, err := p.prober.DialTCP(ctx, job.target.IP, job.port, timeout)
					rttMs := time.Since(start).Milliseconds()
					if err == nil {
						_ = conn.Close()
						openPortCount.Add(1)
						stateMu.Lock()
						st := stateByIdx[job.hostIdx]
						if st == nil {
							rttCopy := rttMs
							st = &discoveredHostState{
								target: job.target,
								mac:    p.prober.LookupMAC(ctx, job.target.IP),
								method: DiscoveryModeTCPConnect,
								rttMs:  &rttCopy,
							}
							stateByIdx[job.hostIdx] = st
							liveCount.Add(1)
						}
						st.openPorts = append(st.openPorts, job.port)
						stateMu.Unlock()
					}

					pChecked := int(portsChecked.Add(1))
					if remainingByHost[job.hostIdx].Add(-1) == 0 {
						hostsChecked.Add(1)
					}
					if shouldEmitProgress(pChecked, totalPortProbes) {
						hc := int(hostsChecked.Load())
						lc := int(liveCount.Load())
						op := int(openPortCount.Load())
						emit(ScanProgress{
							Phase:               "port_scan",
							DiscoveryMode:       mode,
							DiscoveryModeReason: modeReason,
							HostsTotal:          hostsTotal,
							HostsChecked:        hc,
							LiveHosts:           lc,
							PortsTotal:          totalPortProbes,
							PortsChecked:        pChecked,
							OpenPorts:           op,
							Completed:           pChecked,
							Total:               totalPortProbes,
							Level:               "debug",
							Message:             fmt.Sprintf("TCP scan progress: %d/%d hosts, %d/%d ports probed (%d live, %d open).", hc, hostsTotal, pChecked, totalPortProbes, lc, op),
							Fields: map[string]any{
								"phase": "port_scan",
							},
						})
					}
				}
			}()
		}
		wg.Wait()

		if ctx.Err() != nil {
			return ScanResult{}, ctx.Err()
		}

		for _, st := range stateByIdx {
			if st != nil {
				sort.Ints(st.openPorts)
				liveHosts = append(liveHosts, st)
			}
		}
	} else if len(liveHosts) > 0 && len(ports) > 0 {
		// Phase 2 (ICMP mode): scan configured ports on discovered live hosts that were not already TCP-probed.
		hostsToPortScan := make([]*discoveredHostState, 0, len(liveHosts))
		for _, h := range liveHosts {
			if !h.portsScanned {
				hostsToPortScan = append(hostsToPortScan, h)
			}
		}
		if len(hostsToPortScan) > 0 {
			totalPortProbes := len(hostsToPortScan) * len(ports)
			portsTotalEstimate = totalPortProbes + int(portsChecked.Load())
			emit(ScanProgress{
				Phase:               "port_scan",
				DiscoveryMode:       mode,
				DiscoveryModeReason: modeReason,
				HostsTotal:          hostsTotal,
				HostsChecked:        hostsTotal,
				LiveHosts:           len(liveHosts),
				PortsTotal:          portsTotalEstimate,
				PortsChecked:        int(portsChecked.Load()),
				OpenPorts:           int(openPortCount.Load()),
				Completed:           0,
				Total:               max(totalPortProbes, 1),
				Level:               "info",
				Message:             fmt.Sprintf("Discovered %d live host(s) via %s. Scanning %d port probes.", len(liveHosts), mode, totalPortProbes),
				Fields: map[string]any{
					"phase":          "port_scan",
					"discovery_mode": mode,
					"live_hosts":     len(liveHosts),
					"ports_total":    portsTotalEstimate,
				},
			})

			type portJob struct {
				host *discoveredHostState
				port int
			}
			probeCh := make(chan portJob, min(max(totalPortProbes, 1), concurrency*4))
			go func() {
				defer close(probeCh)
				for _, h := range hostsToPortScan {
					for _, port := range ports {
						select {
						case <-ctx.Done():
							return
						case probeCh <- portJob{host: h, port: port}:
						}
					}
				}
			}()

			var portMu sync.Mutex
			workers := min(concurrency, max(totalPortProbes, 1))
			var wg sync.WaitGroup
			for i := 0; i < workers; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for job := range probeCh {
						if ctx.Err() != nil {
							return
						}
						conn, err := p.prober.DialTCP(ctx, job.host.target.IP, job.port, timeout)
						if err == nil {
							_ = conn.Close()
							openPortCount.Add(1)
							portMu.Lock()
							job.host.openPorts = append(job.host.openPorts, job.port)
							portMu.Unlock()
						}
						pChecked := int(portsChecked.Add(1))
						if shouldEmitProgress(pChecked, portsTotalEstimate) {
							op := int(openPortCount.Load())
							emit(ScanProgress{
								Phase:               "port_scan",
								DiscoveryMode:       mode,
								DiscoveryModeReason: modeReason,
								HostsTotal:          hostsTotal,
								HostsChecked:        hostsTotal,
								LiveHosts:           len(liveHosts),
								PortsTotal:          portsTotalEstimate,
								PortsChecked:        pChecked,
								OpenPorts:           op,
								Completed:           pChecked,
								Total:               portsTotalEstimate,
								Level:               "debug",
								Message:             fmt.Sprintf("Port scan progress: %d/%d ports probed (%d open).", pChecked, portsTotalEstimate, op),
								Fields: map[string]any{
									"phase": "port_scan",
								},
							})
						}
					}
				}()
			}
			wg.Wait()

			if ctx.Err() != nil {
				return ScanResult{}, ctx.Err()
			}
		}
		for _, h := range liveHosts {
			sort.Ints(h.openPorts)
		}
	}

	// Sort live hosts deterministically by IP before fingerprinting.
	sort.Slice(liveHosts, func(i, j int) bool {
		return liveHosts[i].target.IP.Compare(liveHosts[j].target.IP) < 0
	})

	// Phase 3: Enrich live hosts with reverse DNS, mDNS, TLS SANs, and HTTP app fingerprinting.
	findings := make([]ScanFinding, len(liveHosts))
	if len(liveHosts) > 0 {
		emit(ScanProgress{
			Phase:               "fingerprint",
			DiscoveryMode:       mode,
			DiscoveryModeReason: modeReason,
			HostsTotal:          hostsTotal,
			HostsChecked:        hostsTotal,
			LiveHosts:           len(liveHosts),
			PortsTotal:          portsTotalEstimate,
			PortsChecked:        int(portsChecked.Load()),
			OpenPorts:           int(openPortCount.Load()),
			Completed:           0,
			Total:               len(liveHosts),
			Level:               "info",
			Message:             fmt.Sprintf("Fingerprinting %d live host(s) (%d open port(s)).", len(liveHosts), openPortCount.Load()),
			Fields: map[string]any{
				"phase":          "fingerprint",
				"discovery_mode": mode,
				"live_hosts":     len(liveHosts),
				"open_ports":     openPortCount.Load(),
			},
		})

		type enrichJob struct {
			idx  int
			host *discoveredHostState
		}
		enrichCh := make(chan enrichJob, len(liveHosts))
		for i, h := range liveHosts {
			enrichCh <- enrichJob{idx: i, host: h}
		}
		close(enrichCh)

		var fingerprinted atomic.Int64
		workers := min(concurrency, len(liveHosts))
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range enrichCh {
					if ctx.Err() != nil {
						return
					}
					finding := p.inspectHost(ctx, req, job.host, timeout)
					findings[job.idx] = finding
					doneCount := int(fingerprinted.Add(1))

					findingCopy := finding
					msg := fmt.Sprintf("Discovered host %s (%d open port(s))", finding.IPAddress, len(finding.OpenPorts))
					if finding.PrimaryApp != "" {
						msg = fmt.Sprintf("Discovered host %s — %s (%d open port(s))", finding.IPAddress, finding.PrimaryApp, len(finding.OpenPorts))
					} else if len(finding.Hostnames) > 0 {
						msg = fmt.Sprintf("Discovered host %s (%s, %d open port(s))", finding.IPAddress, finding.Hostnames[0], len(finding.OpenPorts))
					}
					emit(ScanProgress{
						Phase:               "fingerprint",
						DiscoveryMode:       mode,
						DiscoveryModeReason: modeReason,
						HostsTotal:          hostsTotal,
						HostsChecked:        hostsTotal,
						LiveHosts:           len(liveHosts),
						PortsTotal:          portsTotalEstimate,
						PortsChecked:        int(portsChecked.Load()),
						OpenPorts:           int(openPortCount.Load()),
						Completed:           doneCount,
						Total:               len(liveHosts),
						Level:               "info",
						Message:             msg,
						Fields: map[string]any{
							"phase":            "fingerprint",
							"ip":               finding.IPAddress,
							"mac":              finding.MACAddress,
							"hostnames":        finding.Hostnames,
							"open_ports_count": len(finding.OpenPorts),
							"primary_app":      finding.PrimaryApp,
							"hosts_checked":    hostsTotal,
							"hosts_total":      hostsTotal,
							"live_hosts":       len(liveHosts),
							"ports_checked":    portsChecked.Load(),
							"open_ports":       openPortCount.Load(),
						},
						Finding: &findingCopy,
					})
				}
			}()
		}
		wg.Wait()
	}

	if ctx.Err() != nil {
		return ScanResult{}, ctx.Err()
	}

	return ScanResult{
		DiscoveryMode:       mode,
		DiscoveryModeReason: modeReason,
		HostsTotal:          hostsTotal,
		HostsChecked:        hostsTotal,
		LiveHosts:           len(liveHosts),
		PortsTotal:          portsTotalEstimate,
		PortsChecked:        int(portsChecked.Load()),
		OpenPorts:           int(openPortCount.Load()),
		Findings:            findings,
	}, nil
}

func (p *PureGoActiveProvider) inspectHost(ctx context.Context, req ScanRequest, host *discoveredHostState, timeout time.Duration) ScanFinding {
	ip := host.target.IP

	mac := host.mac
	if mac == "" {
		mac = p.prober.LookupMAC(ctx, ip)
	}

	dnsTimeout := minDuration(timeout, 600*time.Millisecond)
	var (
		rdnsNames []string
		mdnsName  string
		dnsWg     sync.WaitGroup
	)
	dnsWg.Add(2)
	go func() {
		defer dnsWg.Done()
		if names, err := p.prober.ReverseDNS(ctx, ip, dnsTimeout); err == nil {
			rdnsNames = names
		}
	}()
	go func() {
		defer dnsWg.Done()
		if name, err := p.prober.LookupMDNS(ctx, ip, minDuration(dnsTimeout, 350*time.Millisecond)); err == nil {
			mdnsName = strings.TrimSuffix(strings.TrimSpace(name), ".")
		}
	}()
	dnsWg.Wait()

	primaryHostname := ""
	if len(rdnsNames) > 0 {
		primaryHostname = rdnsNames[0]
	} else if mdnsName != "" {
		primaryHostname = mdnsName
	}

	discoveredPorts := make([]DiscoveredPort, len(host.openPorts))
	if len(host.openPorts) > 0 {
		var pWg sync.WaitGroup
		sem := make(chan struct{}, min(8, len(host.openPorts)))
		for i, port := range host.openPorts {
			pWg.Add(1)
			go func(idx, portNum int) {
				defer pWg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				discoveredPorts[idx] = probePortDetails(ctx, p.prober, ip, portNum, primaryHostname, timeout)
			}(i, port)
		}
		pWg.Wait()
	}

	// Aggregate deduplicated hostnames (rDNS + mDNS + DNS TLS SANs) and TLS SANs.
	hostnames := make([]string, 0)
	hostnameSeen := make(map[string]struct{})
	addHostname := func(raw string) {
		cleaned := strings.TrimSuffix(strings.TrimSpace(raw), ".")
		if cleaned == "" {
			return
		}
		// Skip wildcard or raw IP SANs in hostnames list.
		if strings.HasPrefix(cleaned, "*.") {
			return
		}
		if _, err := netip.ParseAddr(cleaned); err == nil {
			return
		}
		key := strings.ToLower(cleaned)
		if _, exists := hostnameSeen[key]; exists {
			return
		}
		hostnameSeen[key] = struct{}{}
		hostnames = append(hostnames, cleaned)
	}

	for _, n := range rdnsNames {
		addHostname(n)
	}
	addHostname(mdnsName)

	tlsSANs := make([]string, 0)
	sanSeen := make(map[string]struct{})
	for _, dp := range discoveredPorts {
		if dp.TLS == nil {
			continue
		}
		for _, san := range dp.TLS.SANs {
			key := strings.ToLower(san)
			if _, ok := sanSeen[key]; !ok {
				sanSeen[key] = struct{}{}
				tlsSANs = append(tlsSANs, san)
			}
			addHostname(san)
		}
	}
	sort.Strings(tlsSANs)

	primaryApp := pickPrimaryApp(discoveredPorts)

	return ScanFinding{
		ID:                 uuid.NewString(),
		ScanRunID:          req.ScanRunID,
		ProfileID:          req.ProfileID,
		ProviderType:       ProviderTypePureGoActive,
		SubnetID:           host.target.SubnetID,
		IPAddress:          ip.String(),
		MACAddress:         mac,
		Hostnames:          hostnames,
		ReverseDNS:         firstNonEmpty(rdnsNames...),
		MDNSHostname:       mdnsName,
		DiscoveryMethod:    host.method,
		RTTMs:              host.rttMs,
		OpenPorts:          discoveredPorts,
		TLSSANs:            tlsSANs,
		PrimaryApp:         primaryApp,
		FingerprintSummary: portSummary(discoveredPorts),
		DiscoveredAt:       time.Now().UTC(),
	}
}

func pickPrimaryApp(ports []DiscoveredPort) string {
	bestName := ""
	bestScore := 0
	for _, dp := range ports {
		if dp.AppFingerprint == nil {
			continue
		}
		score := 1
		switch dp.AppFingerprint.Confidence {
		case "high":
			score = 3
		case "medium":
			score = 2
		}
		// Prefer richer web apps over generic SSH/Nginx when both exist on the same host.
		if dp.AppFingerprint.AppType != "openssh" && dp.AppFingerprint.AppType != "nginx" {
			score += 2
		}
		if score > bestScore {
			bestScore = score
			bestName = dp.AppFingerprint.AppName
		}
	}
	return bestName
}

func (p *PureGoActiveProvider) resolveICMPProbeResult(ctx context.Context, ip netip.Addr, res HostProbeResult, fallbackMode string) (alive bool, mac string, method string, rttPtr *int64) {
	if res.Alive {
		method = res.Method
		if method == "" {
			method = fallbackMode
		}
		if res.RTT >= 0 {
			ms := res.RTT.Milliseconds()
			rttPtr = &ms
		}
		mac = strings.ToLower(strings.TrimSpace(res.MAC))
		if mac == "" && ip.Unmap().Is4() {
			mac = p.prober.LookupMAC(ctx, ip)
		}
		if mac != "" && method == DiscoveryModeICMP {
			method = DiscoveryModeARPICMP
		}
		return true, mac, method, rttPtr
	}

	// ICMP timed out / no reply: for IPv4 targets, check local ARP neighbor cache for L2 liveness.
	if ctx.Err() == nil && ip.Unmap().Is4() {
		if mac = p.prober.LookupMAC(ctx, ip); mac != "" {
			return true, mac, DiscoveryModeARP, nil
		}
	}
	return false, "", "", nil
}

func combineICMPUnavailableReason(rawReason, unprivReason string) string {
	rawReason = strings.TrimSpace(rawReason)
	unprivReason = strings.TrimSpace(unprivReason)
	switch {
	case rawReason != "" && unprivReason != "":
		return fmt.Sprintf("Raw ICMP and unprivileged datagram ICMP unavailable (%s; %s); falling back to concurrent TCP connect discovery", rawReason, unprivReason)
	case unprivReason != "":
		return fmt.Sprintf("Raw ICMP and unprivileged datagram ICMP unavailable (%s); falling back to concurrent TCP connect discovery", unprivReason)
	case rawReason != "":
		return fmt.Sprintf("Raw ICMP and unprivileged datagram ICMP unavailable (%s); falling back to concurrent TCP connect discovery", rawReason)
	default:
		return "Raw ICMP (CAP_NET_RAW) and unprivileged datagram ICMP (SOCK_DGRAM) unavailable; falling back to concurrent TCP connect discovery"
	}
}

func pingOnlyICMPPermissionError(reason string) error {
	return fmt.Errorf("%w: ping-only scan requires ICMP socket access (%s); grant CAP_NET_RAW or enable unprivileged ICMP (net.ipv4.ping_group_range), or add TCP ports to this scan profile", ErrPermissionDenied, reason)
}

func normalizePorts(ports []int) []int {
	if len(ports) == 0 {
		return nil
	}
	seen := make(map[int]struct{}, len(ports))
	out := make([]int, 0, len(ports))
	for _, p := range ports {
		if p < 1 || p > 65535 {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	sort.Ints(out)
	return out
}

func shouldEmitProgress(completed, total int) bool {
	if completed <= 0 || total <= 0 {
		return false
	}
	if completed == total || completed == 1 {
		return true
	}
	step := max(total/20, 1)
	return completed%step == 0
}
