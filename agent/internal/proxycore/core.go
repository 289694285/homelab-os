// Package proxycore discovers locally installed proxy cores (Open-Box / sing-box,
// OpenClash, Nikki and mihomo) and resolves which Clash-compatible API endpoint
// HomeLab should talk to. Every supported core exposes the same external
// controller API (/version, /configs, /proxies, /connections, ...), so the rest
// of the agent only needs a base URL + secret.
package proxycore

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	CoreAuto      = "auto"
	CoreOpenBox   = "openbox"
	CoreOpenClash = "openclash"
	CoreNikki     = "nikki"
	CoreMihomo    = "mihomo"
	CoreCustom    = "custom"
)

// Candidate is one discovered (or explicitly configured) proxy controller.
type Candidate struct {
	Core    string
	Label   string
	BaseURL string
	Secret  string
}

// Status is the API/telemetry friendly view of a candidate. Secrets never
// leave the agent.
type Status struct {
	Core       string `json:"core"`
	Label      string `json:"label"`
	BaseURL    string `json:"baseUrl"`
	Version    string `json:"version,omitempty"`
	Online     bool   `json:"online"`
	Configured bool   `json:"configured"`
	Selected   bool   `json:"selected"`
	Active     bool   `json:"active"`
}

// Result is the outcome of one resolution pass.
type Result struct {
	Selection  string
	Active     Candidate
	Version    string
	Online     bool
	Candidates []Status
}

// Label returns the human readable product name of a core id.
func Label(core string) string {
	switch core {
	case CoreOpenBox:
		return "Open-Box"
	case CoreOpenClash:
		return "OpenClash"
	case CoreNikki:
		return "Nikki"
	case CoreMihomo:
		return "mihomo"
	case CoreCustom:
		return "mihomo"
	default:
		return ""
	}
}

// NormalizeSelection maps any input to a valid selection value.
func NormalizeSelection(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case CoreOpenBox:
		return CoreOpenBox
	case CoreOpenClash:
		return CoreOpenClash
	case CoreNikki:
		return CoreNikki
	case CoreMihomo:
		return CoreMihomo
	default:
		return CoreAuto
	}
}

// ValidSelection reports whether s is an accepted selection value.
func ValidSelection(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case CoreAuto, CoreOpenBox, CoreOpenClash, CoreNikki, CoreMihomo:
		return true
	default:
		return false
	}
}

// ProbeURLs gives the candidate order for one selection. For "auto" every
// configured core is a candidate; for a specific selection only that core is.
func selectionNeeds(selection string, core string) bool {
	return selection == CoreAuto || selection == core
}

type probeOutcome struct {
	cand    Candidate
	version string
	online  bool
}

// Resolve probes the configured proxy cores and picks the endpoint the agent
// should use. selection is one of auto/openbox/openclash/nikki/mihomo. flag is
// the explicit -mihomo-url/-mihomo-secret configuration; it is used as a
// fallback when nothing else answers (and as the only candidate when selection
// is auto and no other core is installed).
func Resolve(ctx context.Context, client *http.Client, selection string, flag Candidate) Result {
	if client == nil {
		client = &http.Client{Timeout: 1500 * time.Millisecond}
	}
	return resolve(ctx, ConfigCandidates(), selection, flag, func(ctx context.Context, c Candidate) (string, bool) {
		return probeCandidate(ctx, client, c)
	})
}

type probeFunc func(ctx context.Context, c Candidate) (string, bool)

func resolve(ctx context.Context, configured []Candidate, selection string, flag Candidate, probeFn probeFunc) Result {
	selection = NormalizeSelection(selection)
	if selection == CoreAuto && strings.TrimSpace(flag.BaseURL) != "" {
		flag = normalizeCandidate(flag)
	}

	// Probe every configured core so the candidates list always reflects
	// reality; selection decides which one is actually used.
	probe := append([]Candidate(nil), configured...)
	flagIncluded := false
	if strings.TrimSpace(flag.BaseURL) != "" {
		flag.Core = CoreCustom
		flag.Label = Label(CoreCustom)
		flag = normalizeCandidate(flag)
		if selection == CoreAuto || selection == CoreCustom {
			// Only use the flag candidate when it does not duplicate a detected
			// core endpoint (the explicit URL often points at the same port as
			// the installed core with a stale secret in agent.env).
			dup := false
			for _, c := range configured {
				if strings.EqualFold(strings.TrimRight(c.BaseURL, "/"), strings.TrimRight(flag.BaseURL, "/")) {
					dup = true
					break
				}
			}
			if !dup {
				probe = append(probe, flag)
				flagIncluded = true
			}
		}
	}

	outcomes := make([]probeOutcome, len(probe))
	var wg sync.WaitGroup
	for i, c := range probe {
		wg.Add(1)
		go func(i int, c Candidate) {
			defer wg.Done()
			ver, ok := probeFn(ctx, c)
			outcomes[i] = probeOutcome{cand: c, version: ver, online: ok}
		}(i, c)
	}
	wg.Wait()

	res := Result{Selection: selection}
	chosen := -1
	if selection == CoreAuto {
		for i, o := range outcomes {
			if o.online {
				chosen = i
				break
			}
		}
		if chosen < 0 && len(outcomes) > 0 {
			// Nothing answered: keep the first configured core so the status
			// reflects it as stopped.
			chosen = 0
		}
	} else {
		for i, o := range outcomes {
			if o.cand.Core == selection {
				chosen = i
				break
			}
		}
	}
	if chosen >= 0 {
		res.Active = outcomes[chosen].cand
		res.Version = outcomes[chosen].version
		res.Online = outcomes[chosen].online
	} else {
		res.Active = Candidate{Core: selection, Label: Label(selection)}
	}

	// Candidate status list in stable product order.
	for _, c := range configured {
		st := Status{Core: c.Core, Label: c.Label, BaseURL: c.BaseURL, Configured: true}
		for _, o := range outcomes {
			if o.cand.Core == c.Core {
				st.Version = o.version
				st.Online = o.online
			}
		}
		st.Selected = selection == c.Core
		st.Active = res.Active.Core == c.Core
		res.Candidates = append(res.Candidates, st)
	}
	if flagIncluded || selection == CoreCustom {
		st := Status{Core: CoreCustom, Label: Label(CoreCustom), BaseURL: flag.BaseURL, Configured: true, Selected: selection == CoreCustom}
		for _, o := range outcomes {
			if o.cand.Core == CoreCustom {
				st.Version = o.version
				st.Online = o.online
			}
		}
		st.Active = res.Active.Core == CoreCustom
		res.Candidates = append(res.Candidates, st)
	}
	return res
}

func normalizeCandidate(c Candidate) Candidate {
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	if c.BaseURL != "" && !strings.HasPrefix(c.BaseURL, "http://") && !strings.HasPrefix(c.BaseURL, "https://") {
		c.BaseURL = "http://" + c.BaseURL
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	c.Secret = strings.TrimSpace(c.Secret)
	if c.Label == "" {
		c.Label = Label(c.Core)
	}
	return c
}

func probeCandidate(ctx context.Context, client *http.Client, c Candidate) (string, bool) {
	if c.BaseURL == "" {
		return "", false
	}
	pctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, c.BaseURL+"/version", nil)
	if err != nil {
		return "", false
	}
	if c.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.Secret)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", false
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return "", false
	}
	if strings.TrimSpace(v.Version) == "" {
		return "", false
	}
	return v.Version, true
}

// ---- config discovery ----

const openBoxConfigPath = "/opt/open-box/etc/config.json"
const openBoxAltConfigPath = "/etc/open-box/config.json"
const openClashUCIPath = "/etc/config/openclash"
const openClashRuntimeYAML = "/etc/openclash/config.yaml"
const nikkiRuntimeYAML = "/etc/nikki/run/config.yaml"
const nikkiConfigYAML = "/etc/nikki/config.yaml"
const mihomoConfigYAML = "/etc/mihomo/config.yaml"

// ConfigCandidates returns every installed proxy core in preference order.
// Filesystem probes are cheap; callers may cache the result.
func ConfigCandidates() []Candidate {
	var list []Candidate
	if c, ok := openBoxCandidate(openBoxConfigPath, openBoxAltConfigPath); ok {
		list = append(list, c)
	}
	if c, ok := openClashCandidate(openClashUCIPath, openClashRuntimeYAML); ok {
		list = append(list, c)
	}
	if c, ok := nikkiCandidate(nikkiRuntimeYAML, nikkiConfigYAML); ok {
		list = append(list, c)
	}
	if c, ok := mihomoCandidate(mihomoConfigYAML); ok {
		list = append(list, c)
	}
	return list
}

func openBoxCandidate(paths ...string) (Candidate, bool) {
	var (
		addr, secret string
		found        bool
	)
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		found = true
		addr, secret = parseOpenBoxConfig(b)
		if addr != "" || secret != "" {
			break
		}
	}
	if !found {
		return Candidate{}, false
	}
	if strings.TrimSpace(addr) == "" {
		addr = "127.0.0.1:9095"
	}
	return normalizeCandidate(Candidate{Core: CoreOpenBox, BaseURL: addr, Secret: secret}), true
}

// parseOpenBoxConfig extracts experimental.clash_api.{external_controller,secret}
// (and a top-level clash_api object for older builds) from sing-box config.json.
func parseOpenBoxConfig(b []byte) (addr, secret string) {
	var cfg struct {
		Experimental struct {
			ClashAPI struct {
				ExternalController string `json:"external_controller"`
				Secret             string `json:"secret"`
			} `json:"clash_api"`
		} `json:"experimental"`
		ClashAPI struct {
			ExternalController string `json:"external_controller"`
			Secret             string `json:"secret"`
		} `json:"clash_api"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return "", ""
	}
	addr = cfg.Experimental.ClashAPI.ExternalController
	secret = cfg.Experimental.ClashAPI.Secret
	if addr == "" && secret == "" {
		addr = cfg.ClashAPI.ExternalController
		secret = cfg.ClashAPI.Secret
	}
	return strings.TrimSpace(addr), strings.TrimSpace(secret)
}

func openClashCandidate(uciPath, runtimeYAML string) (Candidate, bool) {
	b, err := os.ReadFile(uciPath)
	if err != nil {
		return Candidate{}, false
	}
	port, password := parseOpenClashUCI(string(b))
	addr, secret := "", ""
	if yb, err := os.ReadFile(runtimeYAML); err == nil {
		addr, secret = parseControllerYAML(string(yb))
	}
	if addr == "" {
		if port == "" {
			port = "9090"
		}
		addr = "127.0.0.1:" + port
	}
	if secret == "" {
		secret = password
	}
	return normalizeCandidate(Candidate{Core: CoreOpenClash, BaseURL: addr, Secret: secret}), true
}

// parseOpenClashUCI reads cn_port and dashboard_password from the main
// "config openclash 'config'" section of /etc/config/openclash.
func parseOpenClashUCI(text string) (port, password string) {
	type vals struct{ port, pass string }
	sections := map[string]*vals{}
	var order []string
	cur := ""
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "config ") {
			cur = ""
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[1] == "openclash" {
				cur = "openclash"
				for _, f := range fields[2:] {
					if n := strings.Trim(f, "'\""); n != "" {
						cur = n
					}
				}
				sections[cur] = &vals{}
				order = append(order, cur)
			}
			continue
		}
		v := sections[cur]
		if v == nil || !strings.HasPrefix(line, "option ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		val := strings.Trim(strings.Join(fields[2:], " "), "'\"")
		switch fields[1] {
		case "cn_port":
			v.port = val
		case "dashboard_password":
			v.pass = val
		}
	}
	pick := sections["config"]
	if pick == nil && len(order) > 0 {
		pick = sections[order[0]]
	}
	if pick == nil {
		return "", ""
	}
	return pick.port, pick.pass
}

func nikkiCandidate(paths ...string) (Candidate, bool) {
	if !dirExists("/etc/nikki") && !fileExists("/etc/init.d/nikki") {
		return Candidate{}, false
	}
	addr, secret := "", ""
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		addr, secret = parseControllerYAML(string(b))
		if addr != "" {
			break
		}
	}
	if addr == "" {
		addr = "127.0.0.1:9090"
	}
	return normalizeCandidate(Candidate{Core: CoreNikki, BaseURL: addr, Secret: secret}), true
}

func mihomoCandidate(path string) (Candidate, bool) {
	if !dirExists("/etc/mihomo") && !fileExists("/etc/init.d/mihomo") {
		return Candidate{}, false
	}
	addr, secret := "", ""
	if b, err := os.ReadFile(path); err == nil {
		addr, secret = parseControllerYAML(string(b))
	}
	if addr == "" {
		addr = "127.0.0.1:9090"
	}
	return normalizeCandidate(Candidate{Core: CoreMihomo, BaseURL: addr, Secret: secret}), true
}

var yamlControllerRe = regexp.MustCompile(`^\s*external-controller\s*:\s*['"]?([^'"#\s]+)`)
var yamlSecretRe = regexp.MustCompile(`^\s*secret\s*:\s*['"]?([^'"#\s]+)`)

// parseControllerYAML finds external-controller and secret keys in a mihomo /
// clash style YAML file (top-level keys only, which is how all supported cores
// write them).
func parseControllerYAML(text string) (addr, secret string) {
	for _, raw := range strings.Split(text, "\n") {
		if addr == "" {
			if m := yamlControllerRe.FindStringSubmatch(raw); m != nil {
				addr = m[1]
				continue
			}
		}
		if secret == "" {
			if m := yamlSecretRe.FindStringSubmatch(raw); m != nil {
				secret = m[1]
			}
		}
	}
	return strings.TrimSpace(addr), strings.TrimSpace(secret)
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

