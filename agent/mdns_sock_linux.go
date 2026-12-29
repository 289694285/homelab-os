//go:build linux

package main

import (
	"net"

	"golang.org/x/sys/unix"
)

// setMulticastInterface pins outgoing multicast on c to the LAN interface so
// mDNS queries do not follow the default route out of the WAN interface.
func setMulticastInterface(c *net.UDPConn, ip net.IP) error {
	v4 := ip.To4()
	if v4 == nil {
		return net.ErrClosed
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var setErr error
	var addr [4]byte
	copy(addr[:], v4)
	if err := raw.Control(func(fd uintptr) {
		if err := unix.SetsockoptInet4Addr(int(fd), unix.IPPROTO_IP, unix.IP_MULTICAST_IF, addr); err != nil {
			setErr = err
			return
		}
		setErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_MULTICAST_TTL, 255)
	}); err != nil {
		return err
	}
	return setErr
}
