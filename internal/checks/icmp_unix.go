//go:build linux || darwin

package checks

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	icmpv4EchoRequest = 8
	icmpv4EchoReply   = 0
	icmpv6EchoRequest = 128
	icmpv6EchoReply   = 129
)

func pingICMPUnprivileged(ctx context.Context, addr netip.Addr, seq uint16) (ICMPProbeResult, error) {
	var (
		domain    int
		proto     int
		reqType   byte
		replyType byte
	)
	if addr.Is4() {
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
		if isICMPPermissionErr(err) {
			return ICMPProbeResult{}, ErrICMPPermissionDenied
		}
		return ICMPProbeResult{}, fmt.Errorf("open unprivileged ICMP socket: %w", err)
	}

	if err := unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return ICMPProbeResult{}, fmt.Errorf("configure ICMP socket: %w", err)
	}

	file := os.NewFile(uintptr(fd), "homa-icmp")
	conn, err := net.FilePacketConn(file)
	_ = file.Close()
	if err != nil {
		return ICMPProbeResult{}, fmt.Errorf("wrap ICMP socket: %w", err)
	}
	defer func() {
		_ = conn.Close()
	}()

	deadline := time.Now().Add(5 * time.Second)
	if ctxDeadline, ok := ctx.Deadline(); ok {
		deadline = ctxDeadline
	}
	_ = conn.SetDeadline(deadline)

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
	pkt := buildICMPEchoPacket(reqType, id, seq)

	start := time.Now()
	dst := &net.UDPAddr{IP: net.IP(addr.AsSlice())}
	if _, err := conn.WriteTo(pkt, dst); err != nil {
		if isICMPPermissionErr(err) {
			return ICMPProbeResult{}, ErrICMPPermissionDenied
		}
		return ICMPProbeResult{
			Reachable:      false,
			ResponseTimeMS: time.Since(start).Milliseconds(),
		}, fmt.Errorf("send ICMP echo request: %w", err)
	}

	buf := make([]byte, 1500)
	for {
		n, _, readErr := conn.ReadFrom(buf)
		if readErr != nil {
			elapsed := time.Since(start).Milliseconds()
			if errors.Is(ctx.Err(), context.Canceled) {
				return ICMPProbeResult{Reachable: false, ResponseTimeMS: elapsed}, ctx.Err()
			}
			var netErr net.Error
			if errors.As(readErr, &netErr) && netErr.Timeout() {
				return ICMPProbeResult{Reachable: false, ResponseTimeMS: elapsed}, nil
			}
			return ICMPProbeResult{Reachable: false, ResponseTimeMS: elapsed}, readErr
		}
		if matchICMPEchoReply(buf[:n], replyType, seq) {
			return ICMPProbeResult{
				Reachable:      true,
				ResponseTimeMS: time.Since(start).Milliseconds(),
			}, nil
		}
	}
}

func buildICMPEchoPacket(msgType byte, id, seq uint16) []byte {
	pkt := make([]byte, 16)
	pkt[0] = msgType
	pkt[1] = 0 // code
	binary.BigEndian.PutUint16(pkt[4:6], id)
	binary.BigEndian.PutUint16(pkt[6:8], seq)
	copy(pkt[8:], "homa-chk")
	if msgType == icmpv4EchoRequest {
		binary.BigEndian.PutUint16(pkt[2:4], icmpChecksum(pkt))
	}
	return pkt
}

func matchICMPEchoReply(data []byte, replyType byte, seq uint16) bool {
	if len(data) < 8 {
		return false
	}
	// On macOS, SOCK_DGRAM IPv4 ICMP reads may include the IPv4 header.
	if replyType == icmpv4EchoReply && len(data) >= 20 && (data[0]>>4) == 4 {
		ihl := int(data[0]&0x0f) * 4
		if ihl >= 20 && len(data) >= ihl+8 {
			data = data[ihl:]
		}
	}
	if len(data) < 8 {
		return false
	}
	return data[0] == replyType && data[1] == 0 && binary.BigEndian.Uint16(data[6:8]) == seq
}

func icmpChecksum(b []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i : i+2]))
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1]) << 8
	}
	for (sum >> 16) != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func isICMPPermissionErr(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)
}
