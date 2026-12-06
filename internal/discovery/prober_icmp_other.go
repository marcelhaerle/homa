//go:build !linux && !darwin

package discovery

import (
	"context"
	"net/netip"
	"time"
)

// CheckUnprivilegedICMP reports that unprivileged datagram ICMP sockets are unsupported on this OS.
func (p *RealNetProber) CheckUnprivilegedICMP(_ context.Context) (ipv4OK bool, ipv6OK bool, reason string) {
	return false, false, "Unprivileged datagram ICMP (SOCK_DGRAM) is only supported on Linux and macOS"
}

// ProbeHostUnprivilegedICMP returns ErrPermissionDenied on platforms without SOCK_DGRAM ICMP support.
func (p *RealNetProber) ProbeHostUnprivilegedICMP(_ context.Context, _ netip.Addr, _ time.Duration) (HostProbeResult, error) {
	return HostProbeResult{}, ErrPermissionDenied
}
