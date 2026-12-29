//go:build !linux

package main

import (
	"errors"
	"net"
)

func setMulticastInterface(*net.UDPConn, net.IP) error {
	return errors.New("multicast interface selection requires linux")
}
