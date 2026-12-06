package discovery

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// HostProbeResult represents a privileged ARP or ICMP host-liveness probe outcome.
type HostProbeResult struct {
	Alive  bool
	MAC    string
	Method string // arp, icmp, or arp_icmp
	RTT    time.Duration
}

// NetProber is the thin network-edge seam isolating raw and unprivileged ICMP sockets, TCP dials,
// ARP cache reads, reverse DNS, and mDNS queries so scanning can be tested deterministically.
type NetProber interface {
	CheckRawPrivileges(ctx context.Context) (mode string, reason string, ok bool)
	CheckUnprivilegedICMP(ctx context.Context) (ipv4OK bool, ipv6OK bool, reason string)
	ProbeHostRaw(ctx context.Context, ip netip.Addr, timeout time.Duration) (HostProbeResult, error)
	ProbeHostUnprivilegedICMP(ctx context.Context, ip netip.Addr, timeout time.Duration) (HostProbeResult, error)
	LookupMAC(ctx context.Context, ip netip.Addr) string
	DialTCP(ctx context.Context, ip netip.Addr, port int, timeout time.Duration) (net.Conn, error)
	ReverseDNS(ctx context.Context, ip netip.Addr, timeout time.Duration) ([]string, error)
	LookupMDNS(ctx context.Context, ip netip.Addr, timeout time.Duration) (string, error)
}

// RealNetProber implements NetProber in pure Go (CGO_ENABLED=0) using standard library sockets,
// RFC 792 ICMP Echo packets, Linux /proc/net/arp neighbor cache, net.Resolver, and RFC 6762 mDNS.
type RealNetProber struct {
	arpTablePath string
	icmpSeq      atomic.Uint32
}

// NewRealNetProber constructs the production pure-Go NetProber.
func NewRealNetProber() *RealNetProber {
	return &RealNetProber{
		arpTablePath: "/proc/net/arp",
	}
}

// CheckRawPrivileges probes whether raw ICMP sockets (CAP_NET_RAW) are available to this process.
func (p *RealNetProber) CheckRawPrivileges(ctx context.Context) (string, string, bool) {
	lc := net.ListenConfig{}
	conn, err := lc.ListenPacket(ctx, "ip4:icmp", "0.0.0.0")
	if err != nil {
		if isPermissionErr(err) {
			return DiscoveryModeTCPConnect, "CAP_NET_RAW unavailable; falling back to concurrent TCP connect discovery", false
		}
		return DiscoveryModeTCPConnect, fmt.Sprintf("raw ICMP probe unavailable (%v); falling back to concurrent TCP connect discovery", err), false
	}
	_ = conn.Close()
	return DiscoveryModeARPICMP, "CAP_NET_RAW available; using ARP/ICMP host discovery", true
}

// ProbeHostRaw sends a pure-Go ICMP Echo Request to IPv4 targets over a raw ip4:icmp socket.
func (p *RealNetProber) ProbeHostRaw(ctx context.Context, ip netip.Addr, timeout time.Duration) (HostProbeResult, error) {
	if !ip.IsValid() || !ip.Unmap().Is4() {
		return HostProbeResult{Alive: false}, nil
	}
	ip = ip.Unmap()

	lc := net.ListenConfig{}
	conn, err := lc.ListenPacket(ctx, "ip4:icmp", "0.0.0.0")
	if err != nil {
		if isPermissionErr(err) {
			return HostProbeResult{}, ErrPermissionDenied
		}
		return HostProbeResult{}, err
	}
	defer func() {
		_ = conn.Close()
	}()

	dst := &net.IPAddr{IP: net.IP(ip.AsSlice())}
	return p.probeICMPPacketConn(ctx, conn, ip, dst, icmpv4EchoRequest, icmpv4EchoReply, true, timeout)
}

func (p *RealNetProber) probeICMPPacketConn(
	ctx context.Context,
	conn net.PacketConn,
	ip netip.Addr,
	dst net.Addr,
	reqType byte,
	replyType byte,
	matchID bool,
	timeout time.Duration,
) (HostProbeResult, error) {
	if timeout <= 0 {
		timeout = time.Second
	}
	deadline := time.Now().Add(timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = conn.SetDeadline(deadline)

	// Cancel blocked read promptly if parent context is cancelled.
	stopRead := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.SetDeadline(time.Now())
		case <-stopRead:
		}
	}()
	defer close(stopRead)

	id := uint16(os.Getpid() & 0xffff)
	seq := uint16(p.icmpSeq.Add(1) & 0xffff)
	pkt := buildICMPEchoPacket(reqType, id, seq)

	start := time.Now()
	if _, err := conn.WriteTo(pkt, dst); err != nil {
		if isPermissionErr(err) {
			return HostProbeResult{}, ErrPermissionDenied
		}
		return HostProbeResult{Alive: false}, nil
	}

	buf := make([]byte, 1500)
	for {
		n, peer, readErr := conn.ReadFrom(buf)
		if readErr != nil {
			return HostProbeResult{Alive: false}, nil
		}

		if peer != nil {
			peerIP, ok := extractPeerIP(peer)
			if ok && peerIP != ip {
				continue
			}
		}

		if matchICMPEchoReply(buf[:n], replyType, id, seq, matchID) {
			return HostProbeResult{
				Alive:  true,
				Method: DiscoveryModeICMP,
				RTT:    time.Since(start),
			}, nil
		}
	}
}

// LookupMAC inspects the local Linux ARP neighbor table (/proc/net/arp) for a resolved MAC address.
func (p *RealNetProber) LookupMAC(_ context.Context, ip netip.Addr) string {
	if !ip.IsValid() || !ip.Is4() {
		return ""
	}
	path := p.arpTablePath
	if path == "" {
		path = "/proc/net/arp"
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() {
		_ = f.Close()
	}()

	target := ip.String()
	scanner := bufio.NewScanner(f)
	// Skip header line.
	if !scanner.Scan() {
		return ""
	}
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 {
			continue
		}
		if fields[0] != target {
			continue
		}
		// Linux /proc/net/arp Flags column (fields[2]): 0x2 = ATF_COM (complete/reachable entry).
		// Ignore incomplete (0x0) or zeroed entries to avoid stale false positives.
		flagsVal, flagErr := strconv.ParseInt(strings.TrimPrefix(strings.ToLower(fields[2]), "0x"), 16, 64)
		if flagErr != nil || flagsVal&0x2 == 0 {
			continue
		}
		mac := strings.ToLower(strings.TrimSpace(fields[3]))
		if mac == "" || mac == "00:00:00:00:00:00" {
			continue
		}
		if hw, parseErr := net.ParseMAC(mac); parseErr == nil && len(hw) == 6 {
			return strings.ToLower(hw.String())
		}
	}
	return ""
}

// DialTCP opens a TCP connection to ip:port with the specified timeout.
func (p *RealNetProber) DialTCP(ctx context.Context, ip netip.Addr, port int, timeout time.Duration) (net.Conn, error) {
	if timeout <= 0 {
		timeout = time.Second
	}
	dialer := &net.Dialer{Timeout: timeout}
	return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
}

// ReverseDNS resolves PTR hostnames for ip using Go's pure-Go DNS resolver.
func (p *RealNetProber) ReverseDNS(ctx context.Context, ip netip.Addr, timeout time.Duration) ([]string, error) {
	if !ip.IsValid() {
		return nil, nil
	}
	if timeout <= 0 {
		timeout = 500 * time.Millisecond
	}
	lookupCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	names, err := net.DefaultResolver.LookupAddr(lookupCtx, ip.String())
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, n := range names {
		cleaned := strings.TrimSuffix(strings.TrimSpace(n), ".")
		if cleaned == "" {
			continue
		}
		lower := strings.ToLower(cleaned)
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, cleaned)
	}
	return out, nil
}

// LookupMDNS performs a lightweight pure-Go RFC 6762 mDNS reverse PTR query on 224.0.0.251:5353.
func (p *RealNetProber) LookupMDNS(ctx context.Context, ip netip.Addr, timeout time.Duration) (string, error) {
	if !ip.IsValid() || !ip.Is4() {
		return "", nil
	}
	if timeout <= 0 || timeout > 350*time.Millisecond {
		timeout = 350 * time.Millisecond
	}

	b := ip.As4()
	qname := fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa", b[3], b[2], b[1], b[0])
	query := buildDNSPTRQuery(qname)

	lc := net.ListenConfig{}
	conn, err := lc.ListenPacket(ctx, "udp4", "0.0.0.0:0")
	if err != nil {
		return "", err
	}
	defer func() {
		_ = conn.Close()
	}()

	deadline := time.Now().Add(timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = conn.SetDeadline(deadline)

	mdnsAddr := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	if _, err := conn.WriteTo(query, mdnsAddr); err != nil {
		return "", err
	}

	buf := make([]byte, 1500)
	n, _, err := conn.ReadFrom(buf)
	if err != nil {
		return "", err
	}
	name := parseDNSPTRResponse(buf[:n])
	return strings.TrimSuffix(strings.TrimSpace(name), "."), nil
}

func isPermissionErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrPermissionDenied) || errors.Is(err, os.ErrPermission) ||
		errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "operation not permitted") || strings.Contains(msg, "permission denied")
}

const (
	icmpv4EchoRequest = 8
	icmpv4EchoReply   = 0
	icmpv6EchoRequest = 128
	icmpv6EchoReply   = 129
)

func buildICMPEchoPacket(msgType byte, id, seq uint16) []byte {
	msg := make([]byte, 16)
	msg[0] = msgType
	msg[1] = 0 // Code 0
	binary.BigEndian.PutUint16(msg[4:6], id)
	binary.BigEndian.PutUint16(msg[6:8], seq)
	copy(msg[8:], "homascan")
	if msgType == icmpv4EchoRequest {
		binary.BigEndian.PutUint16(msg[2:4], icmpChecksum(msg))
	}
	return msg
}

func matchICMPEchoReply(buf []byte, replyType byte, wantID, wantSeq uint16, matchID bool) bool {
	// Raw IPv4 sockets and macOS SOCK_DGRAM IPv4 ICMP reads may include the IPv4 header; strip if present.
	if replyType == icmpv4EchoReply && len(buf) >= 20 && (buf[0]>>4) == 4 {
		ihl := int(buf[0]&0x0f) * 4
		if ihl >= 20 && len(buf) >= ihl+8 {
			buf = buf[ihl:]
		}
	}
	if len(buf) < 8 {
		return false
	}
	if buf[0] != replyType || buf[1] != 0 {
		return false
	}
	gotSeq := binary.BigEndian.Uint16(buf[6:8])
	if gotSeq != wantSeq {
		return false
	}
	if matchID {
		return binary.BigEndian.Uint16(buf[4:6]) == wantID
	}
	return true
}

func icmpChecksum(data []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(data); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(data[i : i+2]))
	}
	if len(data)%2 == 1 {
		sum += uint32(data[len(data)-1]) << 8
	}
	for (sum >> 16) > 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func extractPeerIP(addr net.Addr) (netip.Addr, bool) {
	switch a := addr.(type) {
	case *net.IPAddr:
		parsed, ok := netip.AddrFromSlice(a.IP)
		return parsed.Unmap(), ok
	case *net.UDPAddr:
		parsed, ok := netip.AddrFromSlice(a.IP)
		return parsed.Unmap(), ok
	default:
		parsed, err := netip.ParseAddr(addr.String())
		if err != nil {
			return netip.Addr{}, false
		}
		return parsed.Unmap(), true
	}
}

func buildDNSPTRQuery(qname string) []byte {
	buf := make([]byte, 12, 64)
	// Transaction ID 0 for mDNS, Flags 0, QDCOUNT 1.
	binary.BigEndian.PutUint16(buf[4:6], 1)
	for _, label := range strings.Split(qname, ".") {
		if label == "" || len(label) > 63 {
			continue
		}
		buf = append(buf, byte(len(label)))
		buf = append(buf, label...)
	}
	buf = append(buf, 0)          // root label
	buf = append(buf, 0x00, 0x0c) // QTYPE = PTR (12)
	buf = append(buf, 0x00, 0x01) // QCLASS = IN (1)
	return buf
}

func parseDNSPTRResponse(pkt []byte) string {
	if len(pkt) < 12 {
		return ""
	}
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	anCount := int(binary.BigEndian.Uint16(pkt[6:8]))
	if anCount == 0 {
		return ""
	}
	off := 12
	for i := 0; i < qdCount; i++ {
		_, next, ok := readDNSName(pkt, off, 0)
		if !ok || next+4 > len(pkt) {
			return ""
		}
		off = next + 4
	}
	for i := 0; i < anCount; i++ {
		_, next, ok := readDNSName(pkt, off, 0)
		if !ok || next+10 > len(pkt) {
			return ""
		}
		rrType := binary.BigEndian.Uint16(pkt[next : next+2])
		rdLen := int(binary.BigEndian.Uint16(pkt[next+8 : next+10]))
		rdataStart := next + 10
		if rdataStart+rdLen > len(pkt) {
			return ""
		}
		if rrType == 12 { // PTR
			name, _, ptrOK := readDNSName(pkt, rdataStart, 0)
			if ptrOK && name != "" {
				return name
			}
		}
		off = rdataStart + rdLen
	}
	return ""
}

func readDNSName(pkt []byte, off, depth int) (string, int, bool) {
	if depth > 10 {
		return "", 0, false
	}
	var labels []string
	cur := off
	jumped := false
	endOff := off

	for {
		if cur >= len(pkt) {
			return "", 0, false
		}
		length := int(pkt[cur])
		if length == 0 {
			if !jumped {
				endOff = cur + 1
			}
			break
		}
		if length&0xc0 == 0xc0 {
			if cur+1 >= len(pkt) {
				return "", 0, false
			}
			ptr := int(binary.BigEndian.Uint16(pkt[cur:cur+2]) & 0x3fff)
			if !jumped {
				endOff = cur + 2
			}
			suffix, _, ok := readDNSName(pkt, ptr, depth+1)
			if !ok {
				return "", 0, false
			}
			if suffix != "" {
				labels = append(labels, suffix)
			}
			break
		}
		cur++
		if cur+length > len(pkt) {
			return "", 0, false
		}
		labels = append(labels, string(pkt[cur:cur+length]))
		cur += length
	}
	return strings.Join(labels, "."), endOff, true
}
