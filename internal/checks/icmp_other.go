//go:build !linux && !darwin

package checks

import (
	"context"
	"errors"
	"net/netip"
)

func pingICMPUnprivileged(_ context.Context, _ netip.Addr, _ uint16) (ICMPProbeResult, error) {
	return ICMPProbeResult{}, errors.New("unprivileged ICMP ping Checks are only supported on Linux and macOS")
}
