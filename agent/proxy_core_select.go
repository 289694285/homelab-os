package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"homelab-agent/internal/ops"
	"homelab-agent/internal/proxycore"
)

// proxy-core.json stores which local proxy core the operator selected
// ("auto" or a concrete core id). It lives next to the other agent settings.
const proxyCoreFile = "proxy-core.json"
const proxyCoreTTL = 15 * time.Second

// proxyCoreSelector caches the resolved controller endpoint for a short time
// so hot paths (telemetry, requests) do not probe every call.
type proxyCoreSelector struct {
	mu     sync.Mutex
	res    proxycore.Result
	at     time.Time
	loaded bool
}

func proxyCorePath(a *Agent) string {
	if dir := a.life.cfg.DataDir; dir != "" {
		return filepath.Join(dir, proxyCoreFile)
	}
	return ""
}

func proxyCoreSelection(a *Agent) string {
	p := proxyCorePath(a)
	if p == "" {
		return proxycore.CoreAuto
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return proxycore.CoreAuto
	}
	var f struct {
		Core string `json:"core"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return proxycore.CoreAuto
	}
	return proxycore.NormalizeSelection(f.Core)
}

func saveProxyCoreSelection(a *Agent, sel string) error {
	p := proxyCorePath(a)
	if p == "" {
		return os.ErrInvalid
	}
	b, err := json.Marshal(map[string]string{"core": sel})
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

func proxyCoreFlag(a *Agent) proxycore.Candidate {
	return proxycore.Candidate{
		Core:    proxycore.CoreCustom,
		BaseURL: a.life.cfg.MihomoURL,
		Secret:  a.life.cfg.MihomoSecret,
	}
}

// proxyCoreResult resolves (and caches) the active proxy controller. force
// bypasses the cache, e.g. right after the operator changed the selection.
func proxyCoreResult(a *Agent, force bool) proxycore.Result {
	if a == nil {
		return proxycore.Result{}
	}
	s := &a.mihomo.core
	s.mu.Lock()
	defer s.mu.Unlock()
	if !force && s.loaded && time.Since(s.at) < proxyCoreTTL {
		return s.res
	}
	ctx := a.life.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res := proxycore.Resolve(probeCtx, a.life.httpClient, proxyCoreSelection(a), proxyCoreFlag(a))
	s.res, s.at, s.loaded = res, time.Now(), true
	return res
}

func proxyCoreClient(a *Agent) ops.MihomoClientConfig {
	r := proxyCoreResult(a, false)
	return ops.MihomoClientConfig{BaseURL: r.Active.BaseURL, Secret: r.Active.Secret, HTTPClient: a.life.httpClient}
}

func proxyCorePayload(res proxycore.Result) map[string]any {
	cands := res.Candidates
	if cands == nil {
		cands = []proxycore.Status{}
	}
	return map[string]any{
		"selection": res.Selection,
		"active": map[string]any{
			"core":    res.Active.Core,
			"label":   res.Active.Label,
			"baseUrl": res.Active.BaseURL,
			"version": res.Version,
			"online":  res.Online,
		},
		"candidates": cands,
	}
}
