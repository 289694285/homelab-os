package main

import (
	"context"
	"errors"
	"fmt"
	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

// apRoutes exposes the Ruijie AP sign-in window: the console posts the AP
// account/password for a chosen AP node, the agent verifies it against eWeb,
// stores it per AP (0600) for background collection, and immediately pulls
// that AP's info, radios and the client lists of all signed-in APs.
type apRoutes struct{ a *Agent }

func (h apRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/ap/status", h.handleAPStatus)
	mux.HandleFunc("/api/v1/ap/login", h.handleAPLogin)
	mux.HandleFunc("/api/v1/ap/logout", h.handleAPLogout)
	mux.HandleFunc("/api/v1/ap/discover", h.handleAPDiscover)
	mux.HandleFunc("/api/v1/ap/add", h.handleAPAdd)
	mux.HandleFunc("/api/v1/ap/remove", h.handleAPRemove)
}

type apLoginItem struct {
	ID            string        `json:"id"`
	Name          string        `json:"name,omitempty"`
	Model         string        `json:"model,omitempty"`
	Location      string        `json:"location,omitempty"`
	IP            string        `json:"ip,omitempty"`
	MAC           string        `json:"mac,omitempty"`
	BaseURL       string        `json:"baseUrl,omitempty"`
	HasBase       bool          `json:"hasBase"`
	Configured    bool          `json:"configured"`
	Authenticated bool          `json:"authenticated"`
	Username      string        `json:"username,omitempty"`
	Source        string        `json:"source,omitempty"`
	Added         bool          `json:"added,omitempty"`
	Info          *RuijieAPInfo `json:"info,omitempty"`
}

func buildAPLoginItem(target ruijieAPTarget) apLoginItem {
	username, _, source, credsOK := ruijieCredsForTarget(target)
	_, _, authFailed, info := ruijieHealthSnapshotFor(target.ID)
	configured := target.Base != "" && credsOK
	authenticated := configured && !authFailed
	item := apLoginItem{
		ID:            target.ID,
		Name:          target.Name,
		Model:         target.Model,
		Location:      target.Location,
		IP:            target.IP,
		MAC:           target.MAC,
		BaseURL:       target.Base,
		HasBase:       target.Base != "",
		Configured:    configured,
		Authenticated: authenticated,
		Username:      username,
		Source:        source,
		Added:         target.Added,
	}
	if authenticated && info != nil {
		item.Info = info
	}
	return item
}

func (h apRoutes) handleAPStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	targets := ruijieAPTargets()
	items := make([]apLoginItem, 0, len(targets))
	for _, target := range targets {
		items = append(items, buildAPLoginItem(target))
	}
	primary := apLoginItem{}
	if target, ok := ruijiePrimaryTarget(); ok {
		primary = buildAPLoginItem(target)
	}
	resp := map[string]any{
		"ok":            true,
		"aps":           items,
		"hasBase":       primary.HasBase,
		"configured":    primary.Configured,
		"authenticated": primary.Authenticated,
	}
	if primary.Username != "" {
		resp["username"] = primary.Username
	}
	if primary.BaseURL != "" {
		resp["baseUrl"] = primary.BaseURL
	}
	if primary.Source != "" {
		resp["source"] = primary.Source
	}
	if primary.Authenticated && primary.Info != nil {
		resp["info"] = primary.Info
	}
	writeJSON(w, resp)
}

func (h apRoutes) handleAPLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ApID string `json:"apId"`
	}
	if err := decodeJSONBody(w, r, &body, 2048); err != nil {
		writeDecodeJSONError(w, err, "请求参数格式错误")
		return
	}
	apID := strings.TrimSpace(body.ApID)
	target, found := ruijieFindTarget(apID)
	if !found {
		if apID != "" {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "未找到指定的 AP")
		} else {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "站点未配置 AP 地址")
		}
		return
	}
	if err := ruijieSignOutFor(target.ID); err != nil {
		log.Printf("ap logout: %v", err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "退出 AP 登录失败")
		return
	}
	h.a.clearAPRadioCache(target.ID)
	writeJSON(w, map[string]any{"ok": true, "apId": target.ID})
}

func (h apRoutes) handleAPLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ApID     string `json:"apId"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSONBody(w, r, &body, 4096); err != nil {
		writeDecodeJSONError(w, err, "请求参数格式错误")
		return
	}
	username := strings.TrimSpace(body.Username)
	if username == "" {
		username = ruijieDefaultUser
	}
	password := body.Password
	if len(username) > 64 || password == "" || len(password) > 256 {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "请输入 AP 账号和密码")
		return
	}
	apID := strings.TrimSpace(body.ApID)
	target, found := ruijieFindTarget(apID)
	if !found {
		if apID != "" {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "未找到指定的 AP")
		} else {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "站点未配置 AP 地址")
		}
		return
	}
	if target.Base == "" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "站点未配置 AP 地址")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
	sid, token, err := ruijieLogin(ctx, target.Base, username, password)
	cancel()
	if err != nil {
		if errors.Is(err, errRuijieAuthRejected) {
			// A failed sign-in attempt must not invalidate the account the
			// background collector is already using for this AP.
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "AP 账号或密码错误")
			return
		}
		log.Printf("ap login (%s): %v", target.ID, err)
		writeAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "连接 AP 失败，请检查 AP 地址与网络")
		return
	}
	if err := ruijieWriteStoredCredsFor(target.ID, username, password); err != nil {
		log.Printf("ap login: save credentials: %v", err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存 AP 登录信息失败")
		return
	}
	ruijieSetSession(target.ID, target.Base, sid, token)
	ruijieNoteOK(target.ID, nil)

	a := h.a
	var radios []RadioTelemetry
	updatedAt := ""
	if target.Primary {
		// Drop the 45s radio throttle so the first post-login pull reaches the AP.
		a.wireless.mu.Lock()
		a.wireless.radiosChecked = time.Time{}
		a.wireless.mu.Unlock()
	}
	// Works for both the primary AP and console-added APs; each AP is cached
	// and recorded into its own radio history.
	radios, updatedAt = a.refreshRadiosForTarget(target, true)

	apCtx, apCancel := context.WithTimeout(r.Context(), 10*time.Second)
	apMap, apOK := fetchRuijieAPClients(apCtx)
	apCancel()
	if apOK && a.life.ctx.Err() == nil {
		a.wireless.apFailures.observe(a.sub.notify, "ap", "主 AP", true)
		a.wireless.mu.Lock()
		a.wireless.apClients = apMap
		a.wireless.apLastOk = time.Now()
		a.wireless.mu.Unlock()
	}
	a.triggerTelemetryRefresh()

	item := buildAPLoginItem(target)
	writeJSON(w, map[string]any{
		"ok":          true,
		"apId":        target.ID,
		"username":    username,
		"source":      "stored",
		"info":        item.Info,
		"ap":          item,
		"radios":      radios,
		"updatedAt":   updatedAt,
		"clientCount": len(apMap),
	})
}

func (h apRoutes) handleAPDiscover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 16*time.Second)
	defer cancel()
	candidates, scanned, err := ruijieDiscoverAPs(ctx)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	if candidates == nil {
		candidates = []apDiscoverCandidate{}
	}
	writeJSON(w, map[string]any{
		"ok":         true,
		"candidates": candidates,
		"scanned":    scanned,
	})
}

// ruijieNewAPID builds a stable id for a console-added AP without colliding
// with existing site.json or added AP ids.
func ruijieNewAPID(host string) string {
	base := "ap-" + strings.ReplaceAll(host, ".", "-")
	id := base
	for i := 2; ; i++ {
		if _, exists := ruijieFindTarget(id); !exists {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, i)
	}
}

func (h apRoutes) handleAPAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		IP    string `json:"ip"`
		Name  string `json:"name"`
		MAC   string `json:"mac"`
		Model string `json:"model"`
	}
	if err := decodeJSONBody(w, r, &body, 4096); err != nil {
		writeDecodeJSONError(w, err, "请求参数格式错误")
		return
	}
	host, err := ruijieNormalizeAPHost(body.IP)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	site := activeSite()
	if site == nil || site.IsCorrupt() || !site.IsLANHostIP(net.ParseIP(host)) {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "AP 地址必须位于局域网内")
		return
	}
	if existing, ok := ruijieFindTargetByHost(host); ok {
		writeJSON(w, map[string]any{
			"ok":       true,
			"apId":     existing.ID,
			"existing": true,
			"ap":       buildAPLoginItem(existing),
		})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	reachable, isRuijie, _, probedModel := ruijieProbeAP(ctx, host)
	cancel()
	if !reachable {
		writeAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "连接 AP 失败，请检查 AP 地址与网络")
		return
	}
	if !isRuijie {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "该地址不是锐捷 AP")
		return
	}
	name := strings.TrimSpace(body.Name)
	if len(name) > 64 {
		name = name[:64]
	}
	if name == "" {
		name = "AP " + host
	}
	model := strings.TrimSpace(body.Model)
	if model == "" {
		model = probedModel
	}
	if len(model) > 64 {
		model = model[:64]
	}
	mac := strings.ToLower(strings.TrimSpace(body.MAC))
	if mac != "" && len(mac) > 32 {
		mac = ""
	}
	ap := config.APNode{
		ID:        ruijieNewAPID(host),
		Name:      name,
		Model:     model,
		IP:        host,
		MAC:       mac,
		WebDriver: "ruijie-eweb",
	}
	saved, _, err := ruijieAddAPNode(ap)
	if err != nil {
		log.Printf("ap add: save: %v", err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存 AP 地址失败")
		return
	}
	target, ok := ruijieFindTarget(saved.ID)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存 AP 地址失败")
		return
	}
	writeJSON(w, map[string]any{
		"ok":   true,
		"apId": target.ID,
		"ap":   buildAPLoginItem(target),
	})
}

func (h apRoutes) handleAPRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ApID string `json:"apId"`
	}
	if err := decodeJSONBody(w, r, &body, 2048); err != nil {
		writeDecodeJSONError(w, err, "请求参数格式错误")
		return
	}
	apID := strings.TrimSpace(body.ApID)
	target, found := ruijieFindTarget(apID)
	if !found {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "未找到指定的 AP")
		return
	}
	if !target.Added {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "站点配置的 AP 无法在此移除")
		return
	}
	if err := ruijieDeleteStoredCredsFor(target.ID); err != nil {
		log.Printf("ap remove: clear credentials: %v", err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "移除 AP 失败")
		return
	}
	if _, err := ruijieRemoveAddedAPNode(target.ID); err != nil {
		log.Printf("ap remove: save: %v", err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "移除 AP 失败")
		return
	}
	ruijieResetSession(target.ID)
	ruijieClearHealth(target.ID)
	h.a.clearAPRadioCache(target.ID)
	writeJSON(w, map[string]any{"ok": true, "apId": target.ID})
}
