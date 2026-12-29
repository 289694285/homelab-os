package main

import (
	"context"
	"encoding/binary"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// netbiosSweep queries UDP/137 (NBSTAT) of every LAN IPv4 address that does not
// already have an mDNS identity, recovering the computer name of Windows/Linux
// hosts (and many NAS/TV boxes) without their DHCP lease.
func netbiosSweep(ctx context.Context, ips []string, known map[string]bool) map[string]mdnsDevice {
	out := make(map[string]mdnsDevice)
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for _, ip := range ips {
		if ip == "" || known[ip] {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(ip string) {
			defer wg.Done()
			defer func() { <-sem }()
			name := queryNetBIOSName(ctx, ip, 450*time.Millisecond)
			if name == "" {
				return
			}
			mu.Lock()
			out[ip] = mdnsDevice{Name: name, Service: "netbios", IP: ip}
			mu.Unlock()
		}(ip)
	}
	wg.Wait()
	return out
}

// queryNetBIOSName sends a node status request and parses the workstation name.
func queryNetBIOSName(ctx context.Context, ip string, timeout time.Duration) string {
	conn, err := net.DialTimeout("udp4", net.JoinHostPort(ip, "137"), timeout)
	if err != nil {
		return ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// Transaction ID + flags (recursion desired), QDCOUNT=1.
	pkt := []byte{0x42, 0x42, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	// First-level encoded NetBIOS wildcard name "*" (0x2A -> 'CK', 16 bytes).
	pkt = append(pkt, 0x20)
	for i := 0; i < 16; i++ {
		pkt = append(pkt, 'C', 'K')
	}
	pkt = append(pkt, 0x00)
	pkt = append(pkt, 0x00, 0x21, 0x00, 0x01) // NBSTAT, IN
	if _, err := conn.Write(pkt); err != nil {
		return ""
	}
	buf := make([]byte, 1024)
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	n, err := conn.Read(buf)
	if err != nil || n < 12+34+2 {
		return ""
	}
	// Skip header (12), question name (34 bytes: 1+32+1), qtype/qclass (4).
	off := 12 + 34 + 4
	if off+2 > n {
		return ""
	}
	rrType := binary.BigEndian.Uint16(buf[off : off+2])
	if rrType != 0x0021 {
		return ""
	}
	// RR: type(2) class(2) ttl(4) rdlen(2) = 10 bytes, then numNames(1).
	off += 10
	if off+1 > n {
		return ""
	}
	count := int(buf[off])
	off++
	best := ""
	for i := 0; i < count && off+18 <= n; i++ {
		raw := buf[off : off+15]
		suffix := buf[off+15]
		flags := binary.BigEndian.Uint16(buf[off+16 : off+18])
		off += 18
		if suffix != 0x00 || flags&0x8000 != 0 {
			continue
		}
		name := strings.TrimRight(string(raw), " \x00")
		if name == "" || name == "*" || strings.ContainsAny(name, "\x00\x20") {
			continue
		}
		best = strings.ToUpper(name)
		break
	}
	return best
}

// lanArpIPs reads the kernel ARP table and returns LAN client addresses.
func lanArpIPs() []string {
	data, err := os.ReadFile("/proc/net/arp")
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for i, line := range strings.Split(string(data), "\n") {
		if i == 0 {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		ip := f[0]
		if !strings.HasPrefix(ip, "192.168.") && !strings.HasPrefix(ip, "10.") && !strings.HasPrefix(ip, "172.") {
			continue
		}
		if f[3] == "00:00:00:00:00:00" || seen[ip] {
			continue
		}
		seen[ip] = true
		out = append(out, ip)
	}
	return out
}
