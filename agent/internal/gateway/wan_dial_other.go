//go:build !linux

package gateway

import (
	"context"
	"net"
)

func newWANDirectDialContext() func(ctx context.Context, network, addr string) (net.Conn, error) {
	return nil
}
