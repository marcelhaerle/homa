//go:build linux || darwin

package discovery

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// CheckUnprivilegedICMP probes whether unprivileged datagram ICMP sockets (SOCK_DGRAM)
// are permitted for IPv4 and IPv6 on Linux and macOS.
func (p *RealNetProber) CheckUnprivilegedICMP(_ context.Context) (ipv4OK bool, ipv6OK bool, reason string) {
	var errs []string

	if fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, unix.IPPROTO_ICMP); err == nil {
		_ = unix.Close(fd)
		ipv4OK = true
	} else {
		errs = append(errs, fmt.Sprintf("IPv4: %v", err))
	}

	if fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_DGRAM, unix.IPPROTO_ICMPV6); err == nil {
		_ = unix.Close(fd)
		ipv6OK = true
	} else {
		errs = append(errs, fmt.Sprintf("IPv6: %v", err))
	}

	switch {
	case ipv4OK && ipv6OK:
		return true, true, "Unprivileged datagram ICMP (SOCK_DGRAM) available for IPv4 and IPv6; using ICMP host discovery with local ARP enrichment"
	case ipv4OK:
		return true, false, "Unprivileged datagram ICMP (SOCK_DGRAM) available for IPv4; using ICMP host discovery with local ARP enrichment"
	case ipv6OK:
		return false, true, "Unprivileged datagram ICMP (SOCK_DGRAM) available for IPv6; using ICMPv6 host discovery"
	default:
		return false, false, fmt.Sprintf("Unprivileged datagram ICMP (SOCK_DGRAM) unavailable (%s)", strings.Join(errs, "; "))
	}
}

// ProbeHostUnprivilegedICMP sends an ICMP Echo Request (IPv4 or IPv6) over an unprivileged
// SOCK_DGRAM ICMP socket.
func (p *RealNetProber) ProbeHostUnprivilegedICMP(ctx context.Context, ip netip.Addr, timeout time.Duration) (HostProbeResult, error) {
	if !ip.IsValid() {
		return HostProbeResult{Alive: false}, nil
	}
	ip = ip.Unmap()

	var (
		domain    int
		proto     int
		reqType   byte
		replyType byte
	)
	if ip.Is4() {
		domain = unix.AF_INET
		proto = unix.IPPROTO_ICMP
		reqType = icmpv4EchoRequest
		replyType = icmpv4EchoReply
	} else {
		domain = unix.AF_INET6
		proto = unix.IPPROTO_ICMPV6
		reqType = icmpv6EchoRequest
		replyType = icmpv6EchoReply
	}

	fd, err := unix.Socket(domain, unix.SOCK_DGRAM, proto)
	if err != nil {
		if isPermissionErr(err) {
			return HostProbeResult{}, ErrPermissionDenied
		}
		return HostProbeResult{}, fmt.Errorf("open unprivileged ICMP socket: %w", err)
	}

	if err := unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return HostProbeResult{}, fmt.Errorf("configure unprivileged ICMP socket: %w", err)
	}

	file := os.NewFile(uintptr(fd), "homa-discovery-icmp")
	conn, err := net.FilePacketConn(file)
	_ = file.Close()
	if err != nil {
		return HostProbeResult{}, fmt.Errorf("wrap unprivileged ICMP socket: %w", err)
	}
	defer func() {
		_ = conn.Close()
	}()

	// On Linux SOCK_DGRAM ICMP sockets, the kernel overwrites the ICMP identifier with the
	// socket's ephemeral port and filters replies to that socket, so match on type, code, and seq.
	dst := &net.UDPAddr{IP: net.IP(ip.AsSlice())}
	return p.probeICMPPacketConn(ctx, conn, ip, dst, reqType, replyType, false, timeout)
}
