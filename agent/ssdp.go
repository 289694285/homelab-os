package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	ssdpFriendlyName = regexp.MustCompile(`(?is)<friendlyname>\s*([^<]+?)\s*</friendlyname>`)
	ssdpModelName    = regexp.MustCompile(`(?is)<modelname>\s*([^<]+?)\s*</modelname>`)
	ssdpModelDesc    = regexp.MustCompile(`(?is)<modeldescription>\s*([^<]+?)\s*</modeldescription>`)
	ssdpModelNumber  = regexp.MustCompile(`(?is)<modelnumber>\s*([^<]+?)\s*</modelnumber>`)
	ssdpManufacturer = regexp.MustCompile(`(?is)<manufacturer>\s*([^<]+?)\s*</manufacturer>`)
)

type ssdpResponse struct {
	ip       string
	location string
	server   string
	usn      string
}

// ssdpSweep discovers UPnP/DLNA devices (smart TVs, media boxes, NAS, printers,
// routers) through an SSDP M-SEARCH and reads the device description XML for
// their friendly name and model. Many of these devices advertise nothing over
// mDNS and have no NetBIOS name, so this is the only place their real identity
// can be recovered from.
func ssdpSweep(ctx context.Context, lanIP net.IP, known map[string]bool) map[string]mdnsDevice {
	out := make(map[string]mdnsDevice)
	if lanIP == nil {
		return out
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return out
	}
	defer conn.Close()
	_ = setMulticastInterface(conn, lanIP)

	group := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	msg := []byte("M-SEARCH * HTTP/1.1\r\n" +
		"HOST: 239.255.255.250:1900\r\n" +
		"MAN: \"ssdp:discover\"\r\n" +
		"MX: 2\r\n" +
		"ST: upnp:rootdevice\r\n\r\n")

	_ = conn.SetWriteDeadline(time.Now().Add(300 * time.Millisecond))
	_, _ = conn.WriteToUDP(msg, group)

	deadline := time.Now().Add(1500 * time.Millisecond)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	responses := make(map[string]ssdpResponse)
	buf := make([]byte, 4096)
	resent := false
	start := time.Now()
	for {
		if ctx.Err() != nil || time.Now().After(deadline) {
			break
		}
		if !resent && time.Since(start) >= 500*time.Millisecond {
			resent = true
			_ = conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
			_, _ = conn.WriteToUDP(msg, group)
		}
		_ = conn.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		n, addr, rerr := conn.ReadFromUDP(buf)
		if rerr != nil {
			continue
		}
		if addr == nil || addr.IP == nil {
			continue
		}
		ip := addr.IP.To4()
		if ip == nil || known[ip.String()] {
			continue
		}
		text := string(buf[:n])
		headers := parseSSDPHeaders(text)
		loc := headers["location"]
		if loc == "" {
			continue
		}
		key := ip.String()
		if _, ok := responses[key]; ok {
			continue
		}
		responses[key] = ssdpResponse{ip: key, location: loc, server: headers["server"], usn: headers["usn"]}
	}
	if len(responses) == 0 {
		return out
	}

	client := &http.Client{Timeout: 1200 * time.Millisecond}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for ip, resp := range responses {
		wg.Add(1)
		sem <- struct{}{}
		go func(ip string, resp ssdpResponse) {
			defer wg.Done()
			defer func() { <-sem }()
			dev := fetchUPnPIdentity(ctx, client, resp)
			if dev.Name == "" && dev.Model == "" {
				return
			}
			mu.Lock()
			out[ip] = dev
			mu.Unlock()
		}(ip, resp)
	}
	wg.Wait()
	return out
}

func parseSSDPHeaders(raw string) map[string]string {
	out := make(map[string]string)
	for i, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if i == 0 || line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	return out
}

func fetchUPnPIdentity(ctx context.Context, client *http.Client, resp ssdpResponse) mdnsDevice {
	dev := mdnsDevice{IP: resp.ip, Service: "upnp"}
	reqCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, resp.location, nil)
	if err != nil {
		return dev
	}
	res, err := client.Do(req)
	if err != nil {
		return dev
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 96*1024))
	if err != nil && len(body) == 0 {
		return dev
	}
	xml := string(body)
	if m := ssdpFriendlyName.FindStringSubmatch(xml); len(m) > 1 {
		dev.Name = strings.TrimSpace(m[1])
	}
	if m := ssdpModelName.FindStringSubmatch(xml); len(m) > 1 {
		dev.Model = strings.TrimSpace(m[1])
	} else if m := ssdpModelDesc.FindStringSubmatch(xml); len(m) > 1 {
		dev.Model = strings.TrimSpace(m[1])
	}
	if m := ssdpModelNumber.FindStringSubmatch(xml); len(m) > 1 && dev.Model == "" {
		dev.Model = strings.TrimSpace(m[1])
	}
	if dev.Model == "" {
		if m := ssdpManufacturer.FindStringSubmatch(xml); len(m) > 1 {
			dev.Model = strings.TrimSpace(m[1])
		}
	}
	if dev.Model == "" && resp.server != "" {
		dev.Model = strings.TrimSpace(resp.server)
	}
	return dev
}
