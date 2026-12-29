package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"homelab-agent/internal/config"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ruijie_discover.go adds two console-driven ways to register an AP without
// editing site.json by hand:
//   1) manual AP address entry in the sign-in window;
//   2) LAN discovery from DHCP leases + ARP table followed by an HTTPS probe
//      that fingerprints the Ruijie/Reyee eWeb login page.
// Added APs are stored in <dataDir>/ruijie-ap-nodes.json (0600), merged into
// ruijieAPTargets() and keyed by the same AP id as site.json nodes.

const (
	ruijieAddedAPsFilename = "ruijie-ap-nodes.json"
	ruijieProbeTimeout     = 2500 * time.Millisecond
	ruijieDiscoverWorkers  = 16
	ruijieDiscoverMaxHosts = 96
)

var (
	ruijieAddedAPsMu sync.Mutex

	reRuijieTitle = regexp.MustCompile(`(?i)<title[^>]*>([^<]{0,160})</title>`)
	reRuijieModel = regexp.MustCompile(`(?i)\b(EAP[0-9]{2,4}[A-Za-z0-9-]*|RG-[A-Za-z0-9-]+|RAP[0-9]{2,4}[A-Za-z0-9-]*)\b`)

	ruijieProbeTransport = &http.Transport{
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true}, // AP web UI uses a self-signed cert
		Proxy:             nil,
		DisableKeepAlives: true,
	}
)

type ruijieAddedAPFile struct {
	APs []config.APNode `json:"aps,omitempty"`
}

func ruijieAddedAPsPath() string {
	dir := activeDataDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, ruijieAddedAPsFilename)
}

// ruijieReadAddedAPsLocked loads console-added APs. Caller holds ruijieAddedAPsMu.
func ruijieReadAddedAPsLocked() []config.APNode {
	path := ruijieAddedAPsPath()
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc ruijieAddedAPFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	out := make([]config.APNode, 0, len(doc.APs))
	for i := range doc.APs {
		ap := doc.APs[i]
		ap.WebDriver = "ruijie-eweb"
		ap.IP = strings.TrimSpace(ap.IP)
		ap.WebURL = strings.TrimRight(strings.TrimSpace(ap.WebURL), "/")
		if ap.IP == "" && ap.WebURL == "" {
			continue
		}
		if strings.TrimSpace(ap.ID) == "" {
			ap.ID = ruijieTargetID(ap, i)
		}
		out = append(out, ap)
	}
	return out
}

func ruijieWriteAddedAPsLocked(aps []config.APNode) error {
	path := ruijieAddedAPsPath()
	if path == "" {
		return fmt.Errorf("ruijie: data directory unavailable")
	}
	doc := ruijieAddedAPFile{APs: aps}
	if len(aps) == 0 {
		doc.APs = nil
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(path, raw, 0o600)
}

// siteWithAddedAPs returns a shallow copy of site whose APNodes also contain
// the console-added Ruijie APs (manual address entry / LAN discovery), so
// telemetry, client association and the UI treat them like site.json APs.
func siteWithAddedAPs(site *config.SiteConfig) *config.SiteConfig {
	if site == nil {
		return nil
	}
	added := ruijieAddedAPsSnapshot()
	if len(added) == 0 {
		return site
	}
	knownID := make(map[string]bool, len(site.APNodes))
	knownIP := make(map[string]bool, len(site.APNodes))
	for _, ap := range site.APNodes {
		if id := strings.TrimSpace(ap.ID); id != "" {
			knownID[id] = true
		}
		if ip := strings.TrimSpace(ap.IP); ip != "" {
			knownIP[ip] = true
		}
	}
	out := make([]config.APNode, 0, len(site.APNodes)+len(added))
	out = append(out, site.APNodes...)
	for _, ap := range added {
		id := strings.TrimSpace(ap.ID)
		if id == "" || knownID[id] {
			continue
		}
		if ip := strings.TrimSpace(ap.IP); ip != "" && knownIP[ip] {
			continue
		}
		knownID[id] = true
		out = append(out, ap)
	}
	if len(out) == len(site.APNodes) {
		return site
	}
	cp := *site
	cp.APNodes = out
	return &cp
}

func ruijieAddedAPsSnapshot() []config.APNode {
	ruijieAddedAPsMu.Lock()
	defer ruijieAddedAPsMu.Unlock()
	return ruijieReadAddedAPsLocked()
}

func ruijieAddAPNode(ap config.APNode) (config.APNode, bool, error) {
	ruijieAddedAPsMu.Lock()
	defer ruijieAddedAPsMu.Unlock()
	list := ruijieReadAddedAPsLocked()
	for _, existing := range list {
		if existing.ID == ap.ID || (ap.IP != "" && existing.IP == ap.IP) {
			return existing, false, nil
		}
	}
	list = append(list, ap)
	if err := ruijieWriteAddedAPsLocked(list); err != nil {
		return config.APNode{}, false, err
	}
	return ap, true, nil
}

func ruijieRemoveAddedAPNode(id string) (bool, error) {
	ruijieAddedAPsMu.Lock()
	defer ruijieAddedAPsMu.Unlock()
	list := ruijieReadAddedAPsLocked()
	kept := make([]config.APNode, 0, len(list))
	removed := false
	for _, ap := range list {
		if ap.ID == id {
			removed = true
			continue
		}
		kept = append(kept, ap)
	}
	if !removed {
		return false, nil
	}
	if err := ruijieWriteAddedAPsLocked(kept); err != nil {
		return false, err
	}
	return true, nil
}

// ruijieDeleteStoredCredsFor removes the saved account for an AP entirely
// (used when a console-added AP is removed from the list).
func ruijieDeleteStoredCredsFor(id string) error {
	ruijieCredsMu.Lock()
	defer ruijieCredsMu.Unlock()
	doc := ruijieReadCredsFileLocked()
	if _, ok := doc.Accounts[id]; !ok {
		return nil
	}
	delete(doc.Accounts, id)
	doc.Username, doc.Password, doc.LoggedOut = "", "", false
	return ruijieWriteCredsFileLocked(doc)
}

func ruijieAPHost(ap config.APNode) string {
	if ip := strings.TrimSpace(ap.IP); ip != "" {
		return ip
	}
	if raw := strings.TrimSpace(ap.WebURL); raw != "" {
		if u, err := url.Parse(raw); err == nil {
			return u.Hostname()
		}
	}
	return ""
}

func ruijieTargetHost(t ruijieAPTarget) string {
	if h := strings.TrimSpace(t.IP); h != "" {
		return h
	}
	if t.Base != "" {
		if u, err := url.Parse(t.Base); err == nil {
			return u.Hostname()
		}
	}
	return ""
}

func ruijieFindTargetByHost(host string) (ruijieAPTarget, bool) {
	for _, t := range ruijieAPTargets() {
		if ruijieTargetHost(t) == host {
			return t, true
		}
	}
	return ruijieAPTarget{}, false
}

// ruijieNormalizeAPHost accepts "192.168.100.142", "https://192.168.100.142/"
// or "192.168.100.142:443" and returns the bare IPv4 host.
func ruijieNormalizeAPHost(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("请输入 AP 地址")
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" {
			return "", errors.New("AP 地址格式不正确")
		}
		s = u.Hostname()
	} else if strings.ContainsAny(s, "/?#") {
		u, err := url.Parse("https://" + s)
		if err != nil || u.Hostname() == "" {
			return "", errors.New("AP 地址格式不正确")
		}
		s = u.Hostname()
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.Trim(s, "[]")
	ip := net.ParseIP(s)
	if ip == nil || ip.To4() == nil {
		return "", errors.New("AP 地址格式不正确")
	}
	return ip.To4().String(), nil
}

func ruijieProbeAPFingerprint(body, certInfo string) bool {
	if reRuijieAESKey.MatchString(body) || strings.Contains(body, "GibberishAES") {
		return true
	}
	low := strings.ToLower(body)
	for _, kw := range []string{"ruijie", "reyee", "锐捷", "eweb"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	if strings.Contains(certInfo, "ruijie") || strings.Contains(certInfo, "reyee") {
		return true
	}
	return false
}

// ruijieProbeAP checks whether host serves the Ruijie/Reyee eWeb login page.
func ruijieProbeAP(parent context.Context, host string) (reachable, isRuijie bool, title, model string) {
	ctx, cancel := context.WithTimeout(parent, ruijieProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/cgi-bin/luci/", nil)
	if err != nil {
		return false, false, "", ""
	}
	req.Header.Set("User-Agent", ruijieUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	client := &http.Client{
		Transport: ruijieProbeTransport,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 3 || next.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	res, err := client.Do(req)
	if err != nil {
		return false, false, "", ""
	}
	defer res.Body.Close()
	bodyRaw, _ := io.ReadAll(io.LimitReader(res.Body, 128<<10))
	body := string(bodyRaw)
	certInfo := ""
	if res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
		cert := res.TLS.PeerCertificates[0]
		certInfo = strings.ToLower(cert.Subject.String() + " " + cert.Issuer.String())
	}
	reachable = true
	isRuijie = ruijieProbeAPFingerprint(body, certInfo)
	if m := reRuijieTitle.FindStringSubmatch(body); len(m) > 1 {
		title = strings.TrimSpace(m[1])
	}
	if m := reRuijieModel.FindStringSubmatch(title + " " + body); len(m) > 1 {
		model = strings.ToUpper(strings.TrimSpace(m[1]))
	}
	return
}

type apDiscoverCandidate struct {
	IP         string `json:"ip"`
	MAC        string `json:"mac,omitempty"`
	Hostname   string `json:"hostname,omitempty"`
	Source     string `json:"source,omitempty"`
	Title      string `json:"title,omitempty"`
	Model      string `json:"model,omitempty"`
	Configured bool   `json:"configured"`
	ApID       string `json:"apId,omitempty"`
}

type ruijieLANHost struct {
	ip       string
	mac      string
	hostname string
	sources  map[string]bool
}

func ruijieValidMAC(mac string) bool {
	_, err := net.ParseMAC(mac)
	return err == nil
}

func ruijieCleanHostname(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "*" || s == "-" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r != 0x7f && r != '<' && r != '>' && r != '&' && r != '"' && r != '\'' {
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

func ruijieParseDHCPLeases() map[string]*ruijieLANHost {
	out := make(map[string]*ruijieLANHost)
	paths := []string{
		"/tmp/dhcp.leases",
		"/var/lib/misc/dnsmasq.leases",
		"/var/misc/dnsmasq.leases",
		"/tmp/dnsmasq.leases",
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 4 {
				continue
			}
			ip := net.ParseIP(fields[2])
			if ip == nil || ip.To4() == nil {
				continue
			}
			ipStr := ip.To4().String()
			h := out[ipStr]
			if h == nil {
				h = &ruijieLANHost{ip: ipStr, sources: make(map[string]bool)}
				out[ipStr] = h
			}
			if mac := strings.ToLower(strings.TrimSpace(fields[1])); ruijieValidMAC(mac) {
				h.mac = mac
			}
			if host := ruijieCleanHostname(fields[3]); host != "" && h.hostname == "" {
				h.hostname = host
			}
			h.sources["dhcp"] = true
		}
	}
	return out
}

func ruijieParseARPTable() map[string]*ruijieLANHost {
	out := make(map[string]*ruijieLANHost)
	raw, err := os.ReadFile("/proc/net/arp")
	if err != nil {
		return out
	}
	for i, line := range strings.Split(string(raw), "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		ip := net.ParseIP(fields[0])
		if ip == nil || ip.To4() == nil {
			continue
		}
		if fields[2] == "0x0" {
			continue
		}
		mac := strings.ToLower(strings.TrimSpace(fields[3]))
		if mac == "" || mac == "00:00:00:00:00:00" || !ruijieValidMAC(mac) {
			continue
		}
		ipStr := ip.To4().String()
		h := out[ipStr]
		if h == nil {
			h = &ruijieLANHost{ip: ipStr, sources: make(map[string]bool)}
			out[ipStr] = h
		}
		h.mac = mac
		h.sources["arp"] = true
	}
	return out
}

func ruijieCandidateIPLess(a, b string) bool {
	ia, ib := net.ParseIP(a).To4(), net.ParseIP(b).To4()
	if ia == nil || ib == nil {
		return a < b
	}
	for i := 0; i < 4; i++ {
		if ia[i] != ib[i] {
			return ia[i] < ib[i]
		}
	}
	return false
}

// ruijieDiscoverAPs scans DHCP leases and the ARP table for LAN hosts, probes
// them over HTTPS and returns the ones that answer like a Ruijie/Reyee AP.
func ruijieDiscoverAPs(parent context.Context) ([]apDiscoverCandidate, int, error) {
	site := activeSite()
	if site == nil || site.IsCorrupt() {
		return nil, 0, errors.New("站点配置异常，无法扫描局域网")
	}
	if site.LANNet() == nil {
		return nil, 0, errors.New("站点未配置局域网网段")
	}
	selfIP := strings.TrimSpace(readLanIPv4(site))

	hosts := make(map[string]*ruijieLANHost)
	for ip, h := range ruijieParseDHCPLeases() {
		hosts[ip] = h
	}
	for ip, h := range ruijieParseARPTable() {
		if existing := hosts[ip]; existing != nil {
			if existing.mac == "" {
				existing.mac = h.mac
			}
			for src := range h.sources {
				existing.sources[src] = true
			}
			continue
		}
		hosts[ip] = h
	}

	type probeJob struct {
		ip   string
		mac  string
		host string
		src  string
	}
	jobs := make([]probeJob, 0, len(hosts))
	for ip, h := range hosts {
		parsed := net.ParseIP(ip)
		if parsed == nil || !site.IsLANHostIP(parsed) {
			continue
		}
		if selfIP != "" && ip == selfIP {
			continue
		}
		srcs := make([]string, 0, len(h.sources))
		for _, name := range []string{"dhcp", "arp"} {
			if h.sources[name] {
				srcs = append(srcs, name)
			}
		}
		jobs = append(jobs, probeJob{ip: ip, mac: h.mac, host: h.hostname, src: strings.Join(srcs, "+")})
	}
	sort.Slice(jobs, func(i, j int) bool { return ruijieCandidateIPLess(jobs[i].ip, jobs[j].ip) })
	scanned := len(jobs)
	if len(jobs) > ruijieDiscoverMaxHosts {
		jobs = jobs[:ruijieDiscoverMaxHosts]
	}

	configuredByIP := make(map[string]ruijieAPTarget)
	for _, t := range ruijieAPTargets() {
		if host := ruijieTargetHost(t); host != "" {
			configuredByIP[host] = t
		}
	}

	type probeOut struct {
		job      probeJob
		isRuijie bool
		title    string
		model    string
	}
	results := make([]probeOut, 0, len(jobs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, ruijieDiscoverWorkers)
	probeCtx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	for _, job := range jobs {
		job := job
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-probeCtx.Done():
				return
			}
			defer func() { <-sem }()
			_, isRuijie, title, model := ruijieProbeAP(probeCtx, job.ip)
			if !isRuijie {
				return
			}
			mu.Lock()
			results = append(results, probeOut{job: job, isRuijie: isRuijie, title: title, model: model})
			mu.Unlock()
		}()
	}
	wg.Wait()

	candidates := make([]apDiscoverCandidate, 0, len(results))
	for _, r := range results {
		c := apDiscoverCandidate{
			IP:       r.job.ip,
			MAC:      r.job.mac,
			Hostname: r.job.host,
			Source:   r.job.src,
			Title:    r.title,
			Model:    r.model,
		}
		if t, ok := configuredByIP[r.job.ip]; ok {
			c.Configured = true
			c.ApID = t.ID
		}
		candidates = append(candidates, c)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Configured != candidates[j].Configured {
			return !candidates[i].Configured
		}
		return ruijieCandidateIPLess(candidates[i].IP, candidates[j].IP)
	})
	return candidates, scanned, nil
}
