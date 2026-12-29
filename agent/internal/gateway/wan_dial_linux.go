//go:build linux

package gateway

import (
	"context"
	"errors"
	"net"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// wanBypassMark matches OpenBox's policy rule that sends marked packets through
// the main routing table (the physical WAN) instead of the TUN proxy table.
const wanBypassMark = 0x2000024

func wanBypassSocketControl(network, address string, c syscall.RawConn) error {
	var sockErr error
	if err := c.Control(func(fd uintptr) {
		if iface := pingInterfaceName(); iface != "" {
			if err := unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, iface); err != nil {
				sockErr = err
				return
			}
		}
		if err := unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_MARK, wanBypassMark); err != nil {
			sockErr = err
		}
	}); err != nil {
		return err
	}
	return sockErr
}

// newWANDirectDialContext resolves public speedtest hosts through a real DNS
// server and dials them over the physical WAN. Without this, system DNS returns
// OpenBox fake IPs and the "WAN" speedtest measures the proxy tunnel instead.
func newWANDirectDialContext() func(ctx context.Context, network, addr string) (net.Conn, error) {
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 4 * time.Second, Control: wanBypassSocketControl}
			return d.DialContext(ctx, "udp", "223.5.5.5:53")
		},
	}
	dialer := &net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second, Control: wanBypassSocketControl}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return dialer.DialContext(ctx, network, addr)
		}
		if ip := net.ParseIP(host); ip != nil {
			return dialer.DialContext(ctx, network, addr)
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		ips, err := resolver.LookupIPAddr(lookupCtx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, &net.DNSError{Name: host, Err: "no address for direct WAN dial"}
		}
		chosen := ips[0].IP
		for _, item := range ips {
			if v4 := item.IP.To4(); v4 != nil {
				chosen = v4
				break
			}
		}
		if chosen == nil {
			return nil, errors.New("no usable address for " + host)
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(chosen.String(), port))
	}
}
