package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"homelab-agent/internal/config"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// collect_ruijie.go implements an eWeb (ReyeeOS) collector for Ruijie APs.
// The AP's Web UI does not expose SSH/iwinfo; instead we log into its local
// eWeb JSON API (AES-encrypted password) and read the wireless station list.
//
// Config (site.json apNodes[0]):
//   "webDriver": "ruijie-eweb",
//   "webUrl": "https://192.168.100.141"
// Secret: RUIJIE_AP_PASSWORD environment variable (set in agent.env).

const (
	ruijieUA           = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	ruijieSessionTTL   = 10 * time.Minute
	ruijieRequestLimit = 6 * time.Second
)

var reRuijieAESKey = regexp.MustCompile(`GibberishAES\.enc\(passwordEl\.value,\s*"([0-9a-fA-F]{32})"\)`)

var ruijieHTTPClient = &http.Client{
	Timeout: ruijieRequestLimit,
	Transport: &http.Transport{
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true}, // local AP uses a self-signed cert
		Proxy:             nil,
		DisableKeepAlives: true,
	},
}

type ruijieSessionEntry struct {
	base  string
	sid   string
	token string
	at    time.Time
}

type ruijieSessionStore struct {
	mu      sync.Mutex
	entries map[string]ruijieSessionEntry
}

var ruijieSessions = ruijieSessionStore{entries: make(map[string]ruijieSessionEntry)}

// ruijieCredsFilename stores every AP login entered in the console (0600 in
// the data dir), keyed by the AP's site.json node id. The legacy single-account
// layout is still readable and is migrated to the primary AP on the next write.
const ruijieCredsFilename = "ruijie-ap-auth.json"

const ruijieDefaultUser = "admin"

var errRuijieAuthRejected = errors.New("ruijie login rejected")

type ruijieStoredCreds struct {
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	LoggedOut bool   `json:"loggedOut,omitempty"`
}

type ruijieCredsFile struct {
	Accounts  map[string]ruijieStoredCreds `json:"accounts,omitempty"`
	Username  string                       `json:"username,omitempty"`
	Password  string                       `json:"password,omitempty"`
	LoggedOut bool                         `json:"loggedOut,omitempty"`
}

var ruijieCredsMu sync.Mutex

// RuijieAPInfo is the non-sensitive summary of the AP shown in the console.
// SSID passphrases returned by eWeb are never copied into this struct.
type RuijieAPInfo struct {
	Model       string           `json:"model,omitempty"`
	Product     string           `json:"product,omitempty"`
	Serial      string           `json:"serial,omitempty"`
	Hardware    string           `json:"hardware,omitempty"`
	Firmware    string           `json:"firmware,omitempty"`
	MAC         string           `json:"mac,omitempty"`
	IP          string           `json:"ip,omitempty"`
	Hostname    string           `json:"hostname,omitempty"`
	NetworkName string           `json:"networkName,omitempty"`
	Status      string           `json:"status,omitempty"`
	ClientCount int              `json:"clientCount,omitempty"`
	SSIDs       []RuijieSSIDInfo `json:"ssids,omitempty"`
}

// RuijieSSIDInfo is one advertised SSID on the AP.
type RuijieSSIDInfo struct {
	Name     string `json:"name"`
	Band     string `json:"band,omitempty"`
	Enabled  bool   `json:"enabled"`
	Hidden   bool   `json:"hidden,omitempty"`
	Security string `json:"security,omitempty"`
}

type ruijieHealthState struct {
	lastOK     time.Time
	lastErr    string
	authFailed bool
	info       *RuijieAPInfo
}

type ruijieHealthStore struct {
	mu      sync.Mutex
	entries map[string]*ruijieHealthState
}

var ruijieHealth = ruijieHealthStore{entries: make(map[string]*ruijieHealthState)}

func ruijieHealthEntryLocked(id string) *ruijieHealthState {
	if id == "" {
		id = "primary"
	}
	entry := ruijieHealth.entries[id]
	if entry == nil {
		entry = &ruijieHealthState{}
		ruijieHealth.entries[id] = entry
	}
	return entry
}

func ruijieNoteOK(id string, info *RuijieAPInfo) {
	ruijieHealth.mu.Lock()
	defer ruijieHealth.mu.Unlock()
	entry := ruijieHealthEntryLocked(id)
	entry.lastOK = time.Now()
	entry.lastErr = ""
	entry.authFailed = false
	if info != nil {
		entry.info = info
	}
}

func ruijieNoteError(id string, err error) {
	if err == nil {
		return
	}
	ruijieHealth.mu.Lock()
	defer ruijieHealth.mu.Unlock()
	entry := ruijieHealthEntryLocked(id)
	entry.lastErr = err.Error()
	if errors.Is(err, errRuijieAuthRejected) {
		entry.authFailed = true
	}
}

func ruijieHealthSnapshotFor(id string) (lastOK time.Time, lastErr string, authFailed bool, info *RuijieAPInfo) {
	ruijieHealth.mu.Lock()
	defer ruijieHealth.mu.Unlock()
	entry := ruijieHealth.entries[id]
	if entry == nil {
		return
	}
	lastOK = entry.lastOK
	lastErr = entry.lastErr
	authFailed = entry.authFailed
	if entry.info != nil {
		cp := *entry.info
		if entry.info.SSIDs != nil {
			cp.SSIDs = append([]RuijieSSIDInfo(nil), entry.info.SSIDs...)
		}
		info = &cp
	}
	return
}

func ruijieClearHealth(id string) {
	ruijieHealth.mu.Lock()
	defer ruijieHealth.mu.Unlock()
	delete(ruijieHealth.entries, id)
}

func ruijieCredsPath() string {
	dir := activeDataDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, ruijieCredsFilename)
}

func ruijieReadCredsFileLocked() ruijieCredsFile {
	doc := ruijieCredsFile{Accounts: make(map[string]ruijieStoredCreds)}
	path := ruijieCredsPath()
	if path == "" {
		return doc
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return doc
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ruijieCredsFile{Accounts: make(map[string]ruijieStoredCreds)}
	}
	if doc.Accounts == nil {
		doc.Accounts = make(map[string]ruijieStoredCreds)
	}
	if len(doc.Accounts) == 0 && (doc.Username != "" || doc.Password != "" || doc.LoggedOut) {
		if primary, ok := ruijiePrimaryTarget(); ok {
			doc.Accounts[primary.ID] = ruijieStoredCreds{
				Username:  doc.Username,
				Password:  doc.Password,
				LoggedOut: doc.LoggedOut,
			}
		}
		doc.Username, doc.Password, doc.LoggedOut = "", "", false
	}
	return doc
}

func ruijieWriteCredsFileLocked(doc ruijieCredsFile) error {
	path := ruijieCredsPath()
	if path == "" {
		return fmt.Errorf("ruijie: data directory unavailable")
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(path, raw, 0o600)
}

// ruijieStoredCredsFor reports whether the console saved an account for this
// AP or an explicit sign-out. A sign-out marker suppresses the legacy env
// fallback on the primary AP so "退出登录" really stops background collection
// until the next console login.
func ruijieStoredCredsFor(id string) (username, password string, loggedOut, found bool) {
	ruijieCredsMu.Lock()
	defer ruijieCredsMu.Unlock()
	doc := ruijieReadCredsFileLocked()
	acct, ok := doc.Accounts[id]
	if !ok {
		return "", "", false, false
	}
	if acct.LoggedOut {
		return "", "", true, true
	}
	username = strings.TrimSpace(acct.Username)
	if username == "" {
		username = ruijieDefaultUser
	}
	if acct.Password == "" {
		return "", "", false, false
	}
	return username, acct.Password, false, true
}

func ruijieWriteStoredCredsFor(id, username, password string) error {
	ruijieCredsMu.Lock()
	defer ruijieCredsMu.Unlock()
	doc := ruijieReadCredsFileLocked()
	doc.Accounts[id] = ruijieStoredCreds{Username: username, Password: password}
	doc.Username, doc.Password, doc.LoggedOut = "", "", false
	return ruijieWriteCredsFileLocked(doc)
}

// ruijieSignOutFor clears the saved account and in-memory session of one AP
// so a different account can be entered from the console.
func ruijieSignOutFor(id string) error {
	ruijieCredsMu.Lock()
	doc := ruijieReadCredsFileLocked()
	doc.Accounts[id] = ruijieStoredCreds{LoggedOut: true}
	doc.Username, doc.Password, doc.LoggedOut = "", "", false
	err := ruijieWriteCredsFileLocked(doc)
	ruijieCredsMu.Unlock()
	if err != nil {
		return err
	}
	ruijieResetSession(id)
	ruijieClearHealth(id)
	return nil
}

func ruijieEnvCreds() (username, password string, ok bool) {
	username = strings.TrimSpace(os.Getenv("RUIJIE_AP_USERNAME"))
	if username == "" {
		username = ruijieDefaultUser
	}
	password = os.Getenv("RUIJIE_AP_PASSWORD")
	if password == "" {
		return "", "", false
	}
	return username, password, true
}

type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var q string
		if err := json.Unmarshal([]byte(s), &q); err != nil {
			return err
		}
		*f = flexString(q)
		return nil
	}
	*f = flexString(s)
	return nil
}

type ruijieLoginParams struct {
	Username             string `json:"username"`
	Time                 string `json:"time"`
	Encry                bool   `json:"encry"`
	Pwd                  string `json:"pwd"`
	IsCheckReadAgreement string `json:"isCheckReadAgreement"`
}

type ruijieLoginBody struct {
	Method string            `json:"method"`
	Params ruijieLoginParams `json:"params"`
}

type ruijieClientEntry struct {
	Mac          string     `json:"mac"`
	UserIP       string     `json:"userIp"`
	Name         string     `json:"name"`
	SSID         string     `json:"ssid"`
	Band         string     `json:"band"`
	OnlineTime   string     `json:"onlinetime"`
	HardwareType string     `json:"hardwareType"`
	RSSI         flexString `json:"rssi"`
	RxRate       flexString `json:"rxrate"`
	Channel      flexString `json:"channel"`
	OSType       string     `json:"osType"`
	ActiveTime   flexString `json:"activeTime"`
	HostName     string     `json:"hostName"`
}

// ruijieAPTarget is one Ruijie eWeb AP from site.json apNodes, or an AP added
// from the console (manual address entry / LAN discovery).
type ruijieAPTarget struct {
	ID       string
	Name     string
	Model    string
	Location string
	IP       string
	MAC      string
	Base     string
	Primary  bool
	Added    bool
}

func ruijieTargetBase(ap config.APNode) string {
	base := strings.TrimRight(strings.TrimSpace(ap.WebURL), "/")
	if base == "" && strings.TrimSpace(ap.IP) != "" {
		base = "https://" + strings.TrimSpace(ap.IP)
	}
	return base
}

func ruijieTargetID(ap config.APNode, index int) string {
	if id := strings.TrimSpace(ap.ID); id != "" {
		return id
	}
	if mac := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(ap.MAC), ":", "")); mac != "" {
		return "ap-" + mac
	}
	if ip := strings.TrimSpace(ap.IP); ip != "" {
		return "ap-" + ip
	}
	return fmt.Sprintf("ap-%d", index+1)
}

// ruijieAPTargets lists every Ruijie eWeb AP configured in site.json plus the
// APs added from the console (manual address or LAN discovery).
func ruijieAPTargets() []ruijieAPTarget {
	site := activeSite()
	if site == nil {
		return nil
	}
	out := make([]ruijieAPTarget, 0, len(site.APNodes))
	seen := make(map[string]bool, len(site.APNodes))
	seenHost := make(map[string]bool, len(site.APNodes))
	addTarget := func(ap config.APNode, index int, added bool) {
		id := ruijieTargetID(ap, index)
		if seen[id] {
			return
		}
		host := ruijieAPHost(ap)
		if host != "" && seenHost[host] {
			return
		}
		seen[id] = true
		if host != "" {
			seenHost[host] = true
		}
		out = append(out, ruijieAPTarget{
			ID:       id,
			Name:     strings.TrimSpace(ap.Name),
			Model:    strings.TrimSpace(ap.Model),
			Location: strings.TrimSpace(ap.Location),
			IP:       strings.TrimSpace(ap.IP),
			MAC:      strings.TrimSpace(ap.MAC),
			Base:     ruijieTargetBase(ap),
			Added:    added,
		})
	}
	for i, ap := range site.APNodes {
		if !strings.EqualFold(strings.TrimSpace(ap.WebDriver), "ruijie-eweb") {
			continue
		}
		addTarget(ap, i, false)
	}
	for i, ap := range ruijieAddedAPsSnapshot() {
		if !strings.EqualFold(strings.TrimSpace(ap.WebDriver), "ruijie-eweb") {
			continue
		}
		addTarget(ap, len(site.APNodes)+i, true)
	}
	if len(out) == 0 {
		return nil
	}
	primaryID := ""
	if p, ok := site.PrimaryAP(); ok && strings.EqualFold(strings.TrimSpace(p.WebDriver), "ruijie-eweb") {
		primaryID = strings.TrimSpace(p.ID)
		if primaryID == "" {
			for _, t := range out {
				if t.IP != "" && t.IP == strings.TrimSpace(p.IP) {
					primaryID = t.ID
					break
				}
			}
		}
	}
	marked := false
	for i := range out {
		if primaryID != "" && out[i].ID == primaryID {
			out[i].Primary = true
			marked = true
			break
		}
	}
	// Only a site.json AP can be the primary AP; console-added APs never
	// replace it, so their radios are loaded per AP instead.
	if !marked && !out[0].Added {
		out[0].Primary = true
	}
	return out
}

func ruijiePrimaryTarget() (ruijieAPTarget, bool) {
	for _, target := range ruijieAPTargets() {
		if target.Primary {
			return target, true
		}
	}
	return ruijieAPTarget{}, false
}

func ruijieFindTarget(id string) (ruijieAPTarget, bool) {
	targets := ruijieAPTargets()
	if len(targets) == 0 {
		return ruijieAPTarget{}, false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		for _, target := range targets {
			if target.Primary {
				return target, true
			}
		}
		return targets[0], true
	}
	for _, target := range targets {
		if target.ID == id {
			return target, true
		}
	}
	for _, target := range targets {
		if target.Base == id || (target.IP != "" && target.IP == id) {
			return target, true
		}
	}
	return ruijieAPTarget{}, false
}

// ruijieCredsForTarget returns the effective account: the one saved from the
// console login window first, then (on the primary AP only) the legacy env.
func ruijieCredsForTarget(target ruijieAPTarget) (username, password, source string, ok bool) {
	if u, p, loggedOut, found := ruijieStoredCredsFor(target.ID); found {
		if loggedOut {
			return "", "", "loggedOut", false
		}
		return u, p, "stored", true
	}
	if target.Primary {
		if u, p, envOK := ruijieEnvCreds(); envOK {
			return u, p, "env", true
		}
	}
	return "", "", "", false
}

func ruijieTargetConfig(target ruijieAPTarget) (base, username, password string, ok bool) {
	if strings.TrimSpace(target.Base) == "" {
		return "", "", "", false
	}
	username, password, _, ok = ruijieCredsForTarget(target)
	if !ok {
		return "", "", "", false
	}
	return target.Base, username, password, true
}

// evpBytesToKey mirrors OpenSSL EVP_BytesToKey(MD5, salt) used by GibberishAES.enc.
func evpBytesToKey(password, salt []byte, keyLen, ivLen int) (key, iv []byte) {
	var derived, prev []byte
	for len(derived) < keyLen+ivLen {
		h := md5.New()
		h.Write(prev)
		h.Write(password)
		h.Write(salt)
		prev = h.Sum(nil)
		derived = append(derived, prev...)
	}
	return derived[:keyLen], derived[keyLen : keyLen+ivLen]
}

// ruijieAESEncrypt produces the same `Salted__` base64 format as GibberishAES.enc.
func ruijieAESEncrypt(plain, key string) (string, error) {
	salt := make([]byte, 8)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	k, iv := evpBytesToKey([]byte(key), salt, 32, aes.BlockSize)
	block, err := aes.NewCipher(k)
	if err != nil {
		return "", err
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	data := make([]byte, 0, len(plain)+pad)
	data = append(data, []byte(plain)...)
	data = append(data, bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, data)
	buf := append([]byte("Salted__"), salt...)
	buf = append(buf, out...)
	return base64.StdEncoding.EncodeToString(buf), nil
}

func ruijieNewRequest(ctx context.Context, method, target string, body io.Reader, referer string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ruijieUA)
	req.Header.Set("Accept-Language", "zh-CN")
	req.AddCookie(&http.Cookie{Name: "__APP_LANG__", Value: "zh_cn"})
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	return req, nil
}

func ruijieLogin(ctx context.Context, base, username, password string) (sid, token string, err error) {
	if strings.TrimSpace(username) == "" {
		username = ruijieDefaultUser
	}
	loginURL := base + "/cgi-bin/luci/"
	req, err := ruijieNewRequest(ctx, http.MethodGet, loginURL, nil, "")
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	resp, err := ruijieHTTPClient.Do(req)
	if err != nil {
		return "", "", err
	}
	page, readErr := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	resp.Body.Close()
	if readErr != nil {
		return "", "", readErr
	}
	m := reRuijieAESKey.FindSubmatch(page)
	if len(m) < 2 {
		return "", "", fmt.Errorf("ruijie login page: AES key not found")
	}
	encPwd, err := ruijieAESEncrypt(password, string(m[1]))
	if err != nil {
		return "", "", err
	}
	body, _ := json.Marshal(ruijieLoginBody{
		Method: "login",
		Params: ruijieLoginParams{
			Username:             username,
			Time:                 strconv.FormatInt(time.Now().Unix(), 10),
			Encry:                true,
			Pwd:                  encPwd,
			IsCheckReadAgreement: "true",
		},
	})
	req2, err := ruijieNewRequest(ctx, http.MethodPost, base+"/cgi-bin/luci/api/auth", bytes.NewReader(body), loginURL)
	if err != nil {
		return "", "", err
	}
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Origin", base)
	resp2, err := ruijieHTTPClient.Do(req2)
	if err != nil {
		return "", "", err
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp2.Body, 64*1024))
	resp2.Body.Close()
	if readErr != nil {
		return "", "", readErr
	}
	var parsed struct {
		Code int `json:"code"`
		Data *struct {
			Token string `json:"token"`
			SID   string `json:"sid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", "", fmt.Errorf("ruijie login: bad json: %w", err)
	}
	if parsed.Data == nil || (parsed.Data.SID == "" && parsed.Data.Token == "") {
		return "", "", errRuijieAuthRejected
	}
	return parsed.Data.SID, parsed.Data.Token, nil
}

func ruijieSetSession(id, base, sid, token string) {
	if id == "" {
		return
	}
	ruijieSessions.mu.Lock()
	defer ruijieSessions.mu.Unlock()
	if ruijieSessions.entries == nil {
		ruijieSessions.entries = make(map[string]ruijieSessionEntry)
	}
	ruijieSessions.entries[id] = ruijieSessionEntry{base: base, sid: sid, token: token, at: time.Now()}
}

func ruijieEnsureSession(ctx context.Context, target ruijieAPTarget, username, password string) (sid, token string, err error) {
	ruijieSessions.mu.Lock()
	defer ruijieSessions.mu.Unlock()
	if ruijieSessions.entries == nil {
		ruijieSessions.entries = make(map[string]ruijieSessionEntry)
	}
	if entry, ok := ruijieSessions.entries[target.ID]; ok && entry.base == target.Base && entry.sid != "" && time.Since(entry.at) < ruijieSessionTTL {
		return entry.sid, entry.token, nil
	}
	sid, token, err = ruijieLogin(ctx, target.Base, username, password)
	if err != nil {
		delete(ruijieSessions.entries, target.ID)
		return "", "", err
	}
	ruijieSessions.entries[target.ID] = ruijieSessionEntry{base: target.Base, sid: sid, token: token, at: time.Now()}
	return sid, token, nil
}

func ruijieResetSession(id string) {
	ruijieSessions.mu.Lock()
	defer ruijieSessions.mu.Unlock()
	delete(ruijieSessions.entries, id)
}

func ruijieCallUserList(ctx context.Context, base, sid, token string) ([]ruijieClientEntry, error) {
	payload := `{"method":"devSta.get","params":{"module":"user_list","noParse":true,"async":null,"remoteIp":false,"data":{"devType":"all","dataType":"timely"},"device":"pc"}}`
	target := base + "/cgi-bin/luci/api/cmd?auth=" + url.QueryEscape(sid)
	referer := base + "/cgi-bin/luci/"
	if token != "" {
		referer = base + "/cgi-bin/luci/;stok=" + token + "/admin/home_online"
	}
	req, err := ruijieNewRequest(ctx, http.MethodPost, target, strings.NewReader(payload), referer)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	resp, err := ruijieHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	resp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ruijie user_list: http %d", resp.StatusCode)
	}
	var parsed struct {
		Code int `json:"code"`
		Data *struct {
			Code string              `json:"code"`
			List []ruijieClientEntry `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("ruijie user_list: bad json: %w", err)
	}
	if parsed.Code != 0 || parsed.Data == nil {
		return nil, fmt.Errorf("ruijie user_list: rejected (code=%d)", parsed.Code)
	}
	return parsed.Data.List, nil
}

func ruijieFetchUserList(ctx context.Context, target ruijieAPTarget, username, password string) ([]ruijieClientEntry, error) {
	sid, token, err := ruijieEnsureSession(ctx, target, username, password)
	if err == nil {
		if list, callErr := ruijieCallUserList(ctx, target.Base, sid, token); callErr == nil {
			return list, nil
		}
	}
	ruijieResetSession(target.ID)
	sid, token, err = ruijieEnsureSession(ctx, target, username, password)
	if err != nil {
		return nil, err
	}
	return ruijieCallUserList(ctx, target.Base, sid, token)
}

func parseRuijieLeadingInt(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	i := 0
	if s[0] == '-' || s[0] == '+' {
		i = 1
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0
	}
	n, _ := strconv.Atoi(s[:i])
	return n
}

func ruijieAppendClientEntries(res map[string]apClientInfo, uplinkID string, list []ruijieClientEntry) {
	for _, e := range list {
		mac := strings.ToUpper(strings.TrimSpace(e.Mac))
		if mac == "" {
			continue
		}
		band := "5g"
		lb := strings.ToLower(strings.TrimSpace(e.Band))
		ch := parseRuijieLeadingInt(string(e.Channel))
		switch {
		case strings.Contains(lb, "2.4") || strings.Contains(lb, "2g"):
			band = "2.4g"
		case strings.Contains(lb, "5"):
			band = "5g"
		case ch > 14:
			band = "5g"
		case ch >= 1 && ch <= 14:
			band = "2.4g"
		}
		rssi := parseRuijieLeadingInt(string(e.RSSI))
		res[mac] = apClientInfo{
			Ifname:        "ruijie-" + strings.ReplaceAll(band, ".", ""),
			UplinkNode:    uplinkID,
			Band:          band,
			SSID:          e.SSID,
			Hostname:      e.HostName,
			Online:        true,
			SignalDbm:     rssi,
			UptimeSec:     int64(parseRuijieLeadingInt(string(e.ActiveTime))),
			LinkSpeedMbps: parseRuijieLeadingInt(string(e.RxRate)),
		}
	}
}

// fetchRuijieAPClients returns the station lists of every logged-in Ruijie AP
// in the shape the rest of the agent understands (apClientInfo keyed by MAC).
func fetchRuijieAPClients(parent context.Context) (map[string]apClientInfo, bool) {
	targets := ruijieAPTargets()
	res := make(map[string]apClientInfo)
	anyOK := false
	for _, target := range targets {
		base, username, password, ok := ruijieTargetConfig(target)
		if !ok || base == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(parent, 4*time.Second)
		list, err := ruijieFetchUserList(ctx, target, username, password)
		if err != nil {
			cancel()
			ruijieLogFailure(err)
			ruijieNoteError(target.ID, err)
			continue
		}
		// Populate the AP summary once per boot for APs logged in on the
		// console; the login handler already fetched it on the spot.
		if _, _, _, info := ruijieHealthSnapshotFor(target.ID); info == nil {
			infoCtx, infoCancel := context.WithTimeout(parent, 4*time.Second)
			if info, infoErr := ruijieFetchAPInfoFor(infoCtx, target, username, password); infoErr == nil {
				ruijieNoteOK(target.ID, info)
			} else {
				ruijieNoteError(target.ID, infoErr)
			}
			infoCancel()
		}
		cancel()
		ruijieNoteOK(target.ID, nil)
		anyOK = true
		ruijieAppendClientEntries(res, target.ID, list)
	}
	if !anyOK {
		return res, false
	}
	return res, true
}

var ruijieLogMu sync.Mutex

func ruijieLogFailure(err error) {
	ruijieLogMu.Lock()
	defer ruijieLogMu.Unlock()
	// keep logs from flooding the ring buffer when the AP is unreachable
	if time.Since(ruijieLastLog) < 60*time.Second {
		return
	}
	ruijieLastLog = time.Now()
	fmt.Fprintf(os.Stderr, "ruijie-eweb collector: %v\n", err)
}

var ruijieLastLog time.Time
