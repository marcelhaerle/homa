package checks

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// ErrICMPPermissionDenied is returned when the host OS or container does not permit
// unprivileged ICMP datagram sockets (for example, net.ipv4.ping_group_range excludes Homa's GID).
var ErrICMPPermissionDenied = errors.New(
	`unprivileged ICMP ping is not permitted in this environment: on Linux/Docker enable sysctl net.ipv4.ping_group_range="0 2147483647" (e.g. docker run --sysctl net.ipv4.ping_group_range="0 2147483647") or grant CAP_NET_RAW`,
)

// DNSProbeResult represents the outcome of a DNS lookup probe.
type DNSProbeResult struct {
	Answers        []string
	ResponseTimeMS int64
}

// ICMPProbeResult represents the outcome of an unprivileged ICMP echo probe.
type ICMPProbeResult struct {
	Reachable      bool
	ResponseTimeMS int64
}

// NetProber is the thin network-edge seam isolating DNS queries and unprivileged ICMP
// sockets so Checks can be tested deterministically without external DNS or kernel ICMP privileges.
type NetProber interface {
	LookupDNS(ctx context.Context, name, recordType, resolver string) (DNSProbeResult, error)
	PingICMP(ctx context.Context, host string) (ICMPProbeResult, error)
}

// RealNetProber implements NetProber in pure Go using net.Resolver (PreferGo) and
// unprivileged ICMP datagram sockets.
type RealNetProber struct {
	icmpSeq atomic.Uint32
}

// NewRealNetProber constructs the production pure-Go NetProber for Checks.
func NewRealNetProber() *RealNetProber {
	return &RealNetProber{}
}

// LookupDNS resolves a DNS name for the given record type against either the system
// resolver or an explicit operator-chosen resolver (host or host:port).
func (p *RealNetProber) LookupDNS(ctx context.Context, name, recordType, resolverAddr string) (DNSProbeResult, error) {
	r := net.DefaultResolver
	if trimmed := strings.TrimSpace(resolverAddr); trimmed != "" {
		dialAddr := normalizeDNSResolverAddr(trimmed)
		r = &net.Resolver{
			PreferGo: true,
			Dial: func(dialCtx context.Context, network, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(dialCtx, network, dialAddr)
			},
		}
	}

	rtype := strings.ToUpper(strings.TrimSpace(recordType))
	if rtype == "" {
		rtype = "A"
	}

	start := time.Now()
	var (
		answers []string
		err     error
	)

	switch rtype {
	case "A":
		var ips []netip.Addr
		ips, err = r.LookupNetIP(ctx, "ip4", name)
		for _, ip := range ips {
			answers = append(answers, ip.String())
		}
	case "AAAA":
		var ips []netip.Addr
		ips, err = r.LookupNetIP(ctx, "ip6", name)
		for _, ip := range ips {
			answers = append(answers, ip.String())
		}
	case "CNAME":
		var cname string
		cname, err = r.LookupCNAME(ctx, name)
		if err == nil && strings.TrimSpace(cname) != "" {
			answers = append(answers, strings.TrimSuffix(strings.TrimSpace(cname), "."))
		}
	case "TXT":
		answers, err = r.LookupTXT(ctx, name)
	case "MX":
		var mxs []*net.MX
		mxs, err = r.LookupMX(ctx, name)
		for _, mx := range mxs {
			answers = append(answers, fmt.Sprintf("%d %s", mx.Pref, strings.TrimSuffix(strings.TrimSpace(mx.Host), ".")))
		}
	case "NS":
		var nss []*net.NS
		nss, err = r.LookupNS(ctx, name)
		for _, ns := range nss {
			answers = append(answers, strings.TrimSuffix(strings.TrimSpace(ns.Host), "."))
		}
	case "PTR":
		var ptrs []string
		ptrs, err = r.LookupAddr(ctx, name)
		for _, ptr := range ptrs {
			answers = append(answers, strings.TrimSuffix(strings.TrimSpace(ptr), "."))
		}
	case "SRV":
		var srvs []*net.SRV
		_, srvs, err = r.LookupSRV(ctx, "", "", name)
		for _, srv := range srvs {
			answers = append(answers, fmt.Sprintf("%d %d %d %s", srv.Priority, srv.Weight, srv.Port, strings.TrimSuffix(strings.TrimSpace(srv.Target), ".")))
		}
	default:
		return DNSProbeResult{}, fmt.Errorf("unsupported DNS record type %q", recordType)
	}

	elapsedMS := time.Since(start).Milliseconds()
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return DNSProbeResult{
				Answers:        nil,
				ResponseTimeMS: elapsedMS,
			}, nil
		}
		return DNSProbeResult{ResponseTimeMS: elapsedMS}, err
	}

	sort.Strings(answers)
	return DNSProbeResult{
		Answers:        answers,
		ResponseTimeMS: elapsedMS,
	}, nil
}

// PingICMP sends a single unprivileged ICMP Echo Request to host (IPv4, IPv6, or hostname).
func (p *RealNetProber) PingICMP(ctx context.Context, host string) (ICMPProbeResult, error) {
	addr, err := resolveICMPTarget(ctx, host)
	if err != nil {
		return ICMPProbeResult{}, err
	}
	seq := uint16(p.icmpSeq.Add(1) & 0xffff)
	return pingICMPUnprivileged(ctx, addr, seq)
}

func resolveICMPTarget(ctx context.Context, host string) (netip.Addr, error) {
	trimmed := strings.TrimSpace(host)
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		return addr.Unmap(), nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", trimmed)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("resolve ICMP host %q: %w", trimmed, err)
	}
	if len(ips) == 0 {
		return netip.Addr{}, fmt.Errorf("resolve ICMP host %q: no IP addresses found", trimmed)
	}
	for _, ip := range ips {
		if ip.Is4() {
			return ip.Unmap(), nil
		}
	}
	return ips[0].Unmap(), nil
}

func normalizeDNSResolverAddr(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if _, _, err := net.SplitHostPort(trimmed); err == nil {
		return trimmed
	}
	return net.JoinHostPort(trimmed, "53")
}
