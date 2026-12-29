package main

import (
	"context"
	"encoding/binary"
	"net"
	"strings"
	"sync"
	"time"
)

// mdnsDevice is what a local service advertisement told us about a LAN host.
type mdnsDevice struct {
	Name    string // friendly name (AirPlay/Cast instance name, NetBIOS name)
	Service string // airplay, raop, googlecast, netbios, ...
	Model   string // product model (AudioAccessory5,1 / iPhone15,2 / Chromecast ...)
	IP      string
	Host    string // announced host label (without .local)
}

// mdnsDiscovery keeps a best-effort IP -> announced service/model table built
// from periodic multicast DNS sweeps on the LAN bridge plus NetBIOS queries.
type mdnsDiscovery struct {
	mu   sync.RWMutex
	byIP map[string]mdnsDevice
}

func newMDNSDiscovery() *mdnsDiscovery {
	return &mdnsDiscovery{byIP: make(map[string]mdnsDevice)}
}

// Lookup returns the last advertisement seen for an IPv4 address.
func (m *mdnsDiscovery) Lookup(ip string) (mdnsDevice, bool) {
	if m == nil {
		return mdnsDevice{}, false
	}
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return mdnsDevice{}, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	d, ok := m.byIP[ip]
	return d, ok
}

// mdnsServiceRank orders discovery sources: mDNS service advertisements are the
// richest identity, then UPnP descriptions, then bare NetBIOS names.
func mdnsServiceRank(svc string) int {
	switch svc {
	case "":
		return 0
	case "netbios":
		return 1
	case "upnp":
		return 2
	default:
		return 3
	}
}

func (m *mdnsDiscovery) merge(found map[string]mdnsDevice) {
	if m == nil || len(found) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for ip, d := range found {
		if ip == "" || (d.Model == "" && d.Service == "" && d.Name == "" && d.Host == "") {
			continue
		}
		cur, ok := m.byIP[ip]
		if !ok {
			if len(m.byIP) >= 1024 {
				continue
			}
			m.byIP[ip] = d
			continue
		}
		dr, cr := mdnsServiceRank(d.Service), mdnsServiceRank(cur.Service)
		// Only let a richer source replace an existing value; equal-ranked
		// sources (e.g. AirPlay vs SMB on the same host) just fill the gaps.
		if d.Model != "" && (cur.Model == "" || dr > cr) {
			cur.Model = d.Model
		}
		if d.Name != "" && (cur.Name == "" || dr > cr) {
			cur.Name = d.Name
		}
		if d.Host != "" && (cur.Host == "" || dr > cr) {
			cur.Host = d.Host
		}
		if dr > cr {
			cur.Service = d.Service
		}
		cur.IP = ip
		m.byIP[ip] = cur
	}
}

var mdnsServiceTypes = []string{
	"_airplay._tcp.local",
	"_raop._tcp.local",
	"_device-info._tcp.local",
	"_googlecast._tcp.local",
	"_hap._tcp.local",
	"_spotify-connect._tcp.local",
	"_workstation._tcp.local",
	"_smb._tcp.local",
	"_ssh._tcp.local",
	"_http._tcp.local",
	"_ipp._tcp.local",
	"_printer._tcp.local",
	"_matter._tcp.local",
}

// Run performs an initial sweep shortly after startup, then refreshes every
// 45 seconds. Results are merged, so a device that stops answering keeps its
// last known identity without blocking the sweep.
func (m *mdnsDiscovery) Run(ctx context.Context) {
	first := time.NewTimer(2 * time.Second)
	defer first.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-first.C:
		case <-time.After(45 * time.Second):
		}
		iface := mdnsLANInterface()
		if iface != nil {
			found := mdnsSweep(ctx, iface, 1800*time.Millisecond)
			m.merge(found)
		}
		if ctx.Err() != nil {
			return
		}
		// UPnP/DLNA description fetch for devices that only speak SSDP
		// (TVs, media boxes, NAS): recovers friendlyName/modelName.
		known := m.snapshotIPs()
		if iface != nil {
			if lanIP := mdnsInterfaceIPv4(iface); lanIP != nil {
				m.merge(ssdpSweep(ctx, lanIP, known))
			}
		}
		if ctx.Err() != nil {
			return
		}
		// NetBIOS name service: recovers computer names of Windows/Linux PCs
		// that do not answer mDNS (or whose DHCP lease was lost on reboot).
		known = m.snapshotIPs()
		nb := netbiosSweep(ctx, lanArpIPs(), known)
		m.merge(nb)
	}
}

func (m *mdnsDiscovery) snapshotIPs() map[string]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]bool, len(m.byIP))
	for ip := range m.byIP {
		out[ip] = true
	}
	return out
}

func mdnsLANInterface() *net.Interface {
	if iface, err := net.InterfaceByName("br-lan"); err == nil {
		if addrs, aerr := iface.Addrs(); aerr == nil {
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
					return iface
				}
			}
		}
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for i := range ifaces {
		iface := &ifaces[i]
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagMulticast == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, aerr := iface.Addrs()
		if aerr != nil {
			continue
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && ipn.IP.IsPrivate() {
				return iface
			}
		}
	}
	return nil
}

func mdnsInterfaceIPv4(iface *net.Interface) net.IP {
	addrs, err := iface.Addrs()
	if err != nil {
		return nil
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			if v4 := ipn.IP.To4(); v4 != nil {
				return v4
			}
		}
	}
	return nil
}

func mdnsBuildQuery(service string) []byte {
	msg := make([]byte, 12, 64)
	// Standard query, one question.
	binary.BigEndian.PutUint16(msg[4:6], 1)
	for _, label := range strings.Split(service, ".") {
		if label == "" {
			continue
		}
		msg = append(msg, byte(len(label)))
		msg = append(msg, label...)
	}
	msg = append(msg, 0)
	// PTR, IN
	msg = append(msg, 0, 12, 0, 1)
	return msg
}

// mdnsSweep sends PTR queries for the supported services and collects every
// response before timeout, correlating SRV/TXT/A records into per-IP identities.
// A query from a non-5353 source port gets a legacy unicast reply, so both the
// query socket and the multicast listener are read.
func mdnsSweep(ctx context.Context, iface *net.Interface, timeout time.Duration) map[string]mdnsDevice {
	result := make(map[string]mdnsDevice)
	ip := mdnsInterfaceIPv4(iface)
	if ip == nil {
		return result
	}
	group := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	recv, err := net.ListenMulticastUDP("udp4", iface, group)
	if err != nil {
		return result
	}
	defer recv.Close()

	send, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return result
	}
	defer send.Close()
	if err := setMulticastInterface(send, ip); err != nil {
		return result
	}

	type instance struct {
		service string
		name    string
		model   string
		target  string
	}
	instances := make(map[string]*instance)
	hostIPs := make(map[string]string)

	ensureInstance := func(full string) *instance {
		key := strings.ToLower(full)
		it := instances[key]
		if it == nil {
			it = &instance{service: normalizeMDNSService(full), name: mdnsInstanceLabel(full)}
			instances[key] = it
		} else if it.service == "" {
			it.service = normalizeMDNSService(full)
		}
		return it
	}

	consume := func(pkt []byte) {
		for _, rec := range parseMDNSPacket(pkt) {
			switch rec.typ {
			case 12: // PTR
				if normalizeMDNSService(rec.name) == "" {
					continue
				}
				ensureInstance(rec.target)
			case 16: // TXT
				if normalizeMDNSService(rec.name) == "" {
					continue
				}
				it := ensureInstance(rec.name)
				model := firstTXT(rec.txt, "model", "md", "am")
				if model != "" && it.model == "" {
					it.model = model
				}
				fn := firstTXT(rec.txt, "fn", "name")
				if fn != "" && fn != "=" {
					it.name = fn
				}
			case 33: // SRV
				if normalizeMDNSService(rec.name) == "" {
					continue
				}
				it := ensureInstance(rec.name)
				it.target = strings.ToLower(rec.target)
			case 1: // A
				if rec.ip != "" {
					hostIPs[strings.ToLower(rec.name)] = rec.ip
				}
			}
		}
	}

	packets := make(chan []byte, 64)
	go func() {
		b := make([]byte, 9000)
		for {
			n, _, rerr := recv.ReadFromUDP(b)
			if rerr != nil {
				return
			}
			select {
			case packets <- append([]byte(nil), b[:n]...):
			default:
			}
		}
	}()

	for _, svc := range mdnsServiceTypes {
		_, _ = send.WriteToUDP(mdnsBuildQuery(svc), group)
	}
	start := time.Now()
	resent := false
	deadline := time.Now().Add(timeout)
	buf := make([]byte, 9000)
	for {
		if ctx.Err() != nil {
			break
		}
		now := time.Now()
		if now.After(deadline) {
			break
		}
		if !resent && now.Sub(start) >= 600*time.Millisecond {
			resent = true
			for _, svc := range mdnsServiceTypes {
				_, _ = send.WriteToUDP(mdnsBuildQuery(svc), group)
			}
		}
		readUntil := now.Add(120 * time.Millisecond)
		if readUntil.After(deadline) {
			readUntil = deadline
		}
		_ = send.SetReadDeadline(readUntil)
		if n, _, rerr := send.ReadFromUDP(buf); rerr == nil {
			consume(buf[:n])
		}
		for drained := false; !drained; {
			select {
			case pkt := <-packets:
				consume(pkt)
			default:
				drained = true
			}
		}
	}
	for _, it := range instances {
		if it == nil || it.service == "" {
			continue
		}
		host := strings.ToLower(strings.TrimSuffix(it.target, "."))
		ip := hostIPs[host]
		if ip == "" {
			continue
		}
		next := mdnsDevice{
			Name:    strings.TrimSpace(it.name),
			Service: it.service,
			Model:   strings.TrimSpace(it.model),
			IP:      ip,
			Host:    strings.TrimSuffix(host, ".local"),
		}
		// One host often advertises several services (e.g. a HomePod answers
		// both AirPlay and HomeKit): keep the richest record per IP.
		if prev, ok := result[ip]; ok {
			pScore := mdnsInstanceScore(prev)
			nScore := mdnsInstanceScore(next)
			if pScore > nScore {
				continue
			}
			if pScore == nScore && prev.Model != "" && next.Model == "" {
				next.Model = prev.Model
			}
			if pScore == nScore && prev.Name != "" && next.Name == "" {
				next.Name = prev.Name
			}
		}
		result[ip] = next
	}
	return result
}

func mdnsInstanceScore(d mdnsDevice) int {
	base := 10
	switch d.Service {
	case "airplay":
		base = 100
	case "deviceinfo":
		base = 90
	case "googlecast":
		base = 80
	case "raop":
		base = 70
	case "homekit":
		base = 60
	}
	if d.Model != "" {
		base += 4
	}
	if d.Name != "" {
		base += 2
	}
	return base
}

func firstTXT(txt map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(txt[k]); v != "" {
			return v
		}
	}
	return ""
}

func normalizeMDNSService(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, "_airplay._tcp.local"):
		return "airplay"
	case strings.HasSuffix(lower, "_raop._tcp.local"):
		return "raop"
	case strings.HasSuffix(lower, "_device-info._tcp.local"):
		return "deviceinfo"
	case strings.HasSuffix(lower, "_googlecast._tcp.local"):
		return "googlecast"
	case strings.HasSuffix(lower, "_hap._tcp.local"):
		return "homekit"
	case strings.HasSuffix(lower, "_spotify-connect._tcp.local"):
		return "spotify"
	case strings.HasSuffix(lower, "_workstation._tcp.local"):
		return "workstation"
	case strings.HasSuffix(lower, "_smb._tcp.local"):
		return "smb"
	case strings.HasSuffix(lower, "_ssh._tcp.local"):
		return "ssh"
	case strings.HasSuffix(lower, "_http._tcp.local"):
		return "http"
	case strings.HasSuffix(lower, "_ipp._tcp.local"):
		return "ipp"
	case strings.HasSuffix(lower, "_printer._tcp.local"):
		return "printer"
	case strings.HasSuffix(lower, "_matter._tcp.local"):
		return "matter"
	default:
		return ""
	}
}

func mdnsInstanceLabel(name string) string {
	first := name
	if i := strings.Index(first, "._"); i > 0 {
		first = first[:i]
	} else if i := strings.IndexByte(first, '.'); i > 0 {
		first = first[:i]
	}
	// RAOP instances look like "AABBCCDDEEFF@somename".
	if i := strings.IndexByte(first, '@'); i >= 0 && i+1 < len(first) {
		first = first[i+1:]
	}
	return strings.TrimSpace(first)
}

type mdnsRecord struct {
	name   string
	typ    uint16
	target string
	ip     string
	txt    map[string]string
}

// dnsReadName decodes a DNS name at off and returns the offset just past it.
func dnsReadName(buf []byte, off int) (string, int, bool) {
	labels := make([]string, 0, 4)
	next := 0
	jumped := false
	steps := 0
	for {
		steps++
		if steps > 128 || off < 0 || off >= len(buf) {
			return "", 0, false
		}
		l := int(buf[off])
		if l == 0 {
			off++
			if !jumped {
				next = off
			}
			return strings.ToLower(strings.Join(labels, ".")), next, true
		}
		if l&0xC0 == 0xC0 {
			if off+1 >= len(buf) {
				return "", 0, false
			}
			ptr := int(binary.BigEndian.Uint16(buf[off:off+2]) & 0x3FFF)
			if !jumped {
				next = off + 2
				jumped = true
			}
			off = ptr
			continue
		}
		if l&0xC0 != 0 {
			return "", 0, false
		}
		off++
		if off+l > len(buf) {
			return "", 0, false
		}
		labels = append(labels, string(buf[off:off+l]))
		off += l
	}
}

// parseMDNSPacket extracts the records we care about from a DNS response.
func parseMDNSPacket(buf []byte) []mdnsRecord {
	if len(buf) < 12 {
		return nil
	}
	qd := int(binary.BigEndian.Uint16(buf[4:6]))
	an := int(binary.BigEndian.Uint16(buf[6:8]))
	ns := int(binary.BigEndian.Uint16(buf[8:10]))
	ar := int(binary.BigEndian.Uint16(buf[10:12]))
	off := 12
	for i := 0; i < qd; i++ {
		_, next, ok := dnsReadName(buf, off)
		if !ok || next+4 > len(buf) {
			return nil
		}
		off = next + 4
	}
	out := make([]mdnsRecord, 0, an+ns+ar)
	for i := 0; i < an+ns+ar; i++ {
		name, next, ok := dnsReadName(buf, off)
		if !ok || next+10 > len(buf) {
			break
		}
		typ := binary.BigEndian.Uint16(buf[next : next+2])
		rdlen := int(binary.BigEndian.Uint16(buf[next+8 : next+10]))
		rdata := next + 10
		if rdata+rdlen > len(buf) {
			break
		}
		rec := mdnsRecord{name: name, typ: typ}
		switch typ {
		case 1: // A
			if rdlen == 4 {
				rec.ip = net.IPv4(buf[rdata], buf[rdata+1], buf[rdata+2], buf[rdata+3]).String()
			}
		case 12: // PTR
			if target, _, tok := dnsReadName(buf, rdata); tok {
				rec.target = target
			}
		case 16: // TXT
			rec.txt = parseMDNSTXT(buf[rdata : rdata+rdlen])
		case 33: // SRV
			if rdlen > 6 {
				if target, _, tok := dnsReadName(buf, rdata+6); tok {
					rec.target = target
				}
			}
		}
		out = append(out, rec)
		off = rdata + rdlen
	}
	return out
}

func parseMDNSTXT(b []byte) map[string]string {
	fields := make(map[string]string)
	off := 0
	for off < len(b) {
		l := int(b[off])
		off++
		if l == 0 || off+l > len(b) {
			if l == 0 {
				continue
			}
			break
		}
		s := string(b[off : off+l])
		off += l
		if k, v, ok := strings.Cut(s, "="); ok {
			fields[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return fields
}
