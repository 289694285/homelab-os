package proxycore

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseOpenBoxConfig(t *testing.T) {
	raw := []byte(`{"experimental":{"clash_api":{"external_controller":"127.0.0.1:9095","secret":"abc123"}},"inbounds":[]}`)
	addr, secret := parseOpenBoxConfig(raw)
	if addr != "127.0.0.1:9095" || secret != "abc123" {
		t.Fatalf("parseOpenBoxConfig = %q, %q", addr, secret)
	}
	addr, secret = parseOpenBoxConfig([]byte(`{"clash_api":{"external_controller":"0.0.0.0:9090","secret":"top"}}`))
	if addr != "0.0.0.0:9090" || secret != "top" {
		t.Fatalf("top-level clash_api = %q, %q", addr, secret)
	}
	if _, secret = parseOpenBoxConfig([]byte(`not json`)); secret != "" {
		t.Fatalf("invalid json should yield empty secret")
	}
}

func TestParseOpenClashUCI(t *testing.T) {
	text := "config openclash 'config'\n\toption cn_port '9090'\n\toption dashboard_password 'Yr7XQ8xX'\n\nconfig openclash 'config2'\n\toption cn_port '9999'\n"
	port, pass := parseOpenClashUCI(text)
	if port != "9090" || pass != "Yr7XQ8xX" {
		t.Fatalf("parseOpenClashUCI = %q, %q", port, pass)
	}
}

func TestParseControllerYAML(t *testing.T) {
	text := "mixed-port: 7890\nexternal-controller: 127.0.0.1:9090\nsecret: 's3cr3t'\n"
	addr, secret := parseControllerYAML(text)
	if addr != "127.0.0.1:9090" || secret != "s3cr3t" {
		t.Fatalf("parseControllerYAML = %q, %q", addr, secret)
	}
	addr, secret = parseControllerYAML("external-controller: '0.0.0.0:9095'\n")
	if addr != "0.0.0.0:9095" || secret != "" {
		t.Fatalf("quoted controller = %q, %q", addr, secret)
	}
}

func TestSelectionHelpers(t *testing.T) {
	for in, want := range map[string]string{
		"":           CoreAuto,
		" Auto ":     CoreAuto,
		"openbox":    CoreOpenBox,
		"OpenClash":  CoreOpenClash,
		"nikki":      CoreNikki,
		"mihomo":     CoreMihomo,
		"bogus":      CoreAuto,
	} {
		if got := NormalizeSelection(in); got != want {
			t.Fatalf("NormalizeSelection(%q) = %q, want %q", in, got, want)
		}
	}
	if ValidSelection("bogus") || ValidSelection(CoreCustom) || !ValidSelection(CoreOpenBox) {
		t.Fatal("ValidSelection mismatch")
	}
}

func TestResolveAutoPicksFirstOnlineCore(t *testing.T) {
	configured := []Candidate{
		{Core: CoreOpenBox, BaseURL: "http://127.0.0.1:9095", Secret: "right"},
		{Core: CoreOpenClash, BaseURL: "http://127.0.0.1:9090", Secret: "pw"},
	}
	flag := Candidate{Core: CoreCustom, BaseURL: "http://127.0.0.1:9095", Secret: "stale"}
	res := resolve(context.Background(), configured, CoreAuto, flag, func(_ context.Context, c Candidate) (string, bool) {
		if c.Core == CoreOpenBox {
			return "1.14.4-openbox-72", true
		}
		return "", false
	})
	if res.Active.Core != CoreOpenBox || res.Active.Secret != "right" || !res.Online || res.Version != "1.14.4-openbox-72" {
		t.Fatalf("active = %+v online=%v ver=%q", res.Active, res.Online, res.Version)
	}
	if len(res.Candidates) != 2 {
		t.Fatalf("flag candidate should be deduped, got %d candidates: %+v", len(res.Candidates), res.Candidates)
	}
	if !res.Candidates[0].Active || !res.Candidates[0].Online || res.Candidates[1].Online {
		t.Fatalf("candidate statuses = %+v", res.Candidates)
	}
}

func TestResolveSkipsOfflinePreferredCore(t *testing.T) {
	configured := []Candidate{
		{Core: CoreOpenBox, BaseURL: "http://127.0.0.1:9095"},
		{Core: CoreOpenClash, BaseURL: "http://127.0.0.1:9090"},
	}
	res := resolve(context.Background(), configured, CoreAuto, Candidate{}, func(_ context.Context, c Candidate) (string, bool) {
		if c.Core == CoreOpenClash {
			return "v1.19.0", true
		}
		return "", false
	})
	if res.Active.Core != CoreOpenClash || res.Version != "v1.19.0" {
		t.Fatalf("active = %+v", res.Active)
	}
}

func TestResolveExplicitSelection(t *testing.T) {
	configured := []Candidate{
		{Core: CoreOpenBox, BaseURL: "http://127.0.0.1:9095"},
		{Core: CoreOpenClash, BaseURL: "http://127.0.0.1:9090"},
	}
	res := resolve(context.Background(), configured, CoreOpenClash, Candidate{}, func(_ context.Context, c Candidate) (string, bool) {
		if c.Core == CoreOpenBox {
			return "1.14", true
		}
		return "", false
	})
	if res.Selection != CoreOpenClash || res.Active.Core != CoreOpenClash || res.Online {
		t.Fatalf("explicit selection should stick to chosen core: %+v online=%v", res.Active, res.Online)
	}
	if res.Candidates[1].Selected != true || res.Candidates[0].Selected != false {
		t.Fatalf("selected flags = %+v", res.Candidates)
	}
}

func TestResolveAutoFallsBackToFirstConfigured(t *testing.T) {
	configured := []Candidate{{Core: CoreOpenBox, BaseURL: "http://127.0.0.1:9095"}}
	res := resolve(context.Background(), configured, CoreAuto, Candidate{}, func(context.Context, Candidate) (string, bool) { return "", false })
	if res.Active.Core != CoreOpenBox || res.Active.BaseURL == "" || res.Online {
		t.Fatalf("fallback active = %+v online=%v", res.Active, res.Online)
	}
}

func TestResolveUsesFlagWhenNothingInstalled(t *testing.T) {
	flag := Candidate{Core: CoreCustom, BaseURL: "127.0.0.1:9095", Secret: "env"}
	res := resolve(context.Background(), nil, CoreAuto, flag, func(_ context.Context, c Candidate) (string, bool) {
		if c.BaseURL == "http://127.0.0.1:9095" && c.Secret == "env" {
			return "1.14", true
		}
		return "", false
	})
	if res.Active.Core != CoreCustom || !res.Online || res.Active.BaseURL != "http://127.0.0.1:9095" {
		t.Fatalf("flag fallback active = %+v online=%v", res.Active, res.Online)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProbeCandidate(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		if r.URL.Path != "/version" {
			rec.WriteHeader(http.StatusNotFound)
		} else if r.Header.Get("Authorization") != "Bearer sec" {
			rec.WriteHeader(http.StatusUnauthorized)
		} else {
			_, _ = rec.WriteString(`{"version":"sing-box 1.14.4-openbox-72"}`)
		}
		return rec.Result(), nil
	})}
	if v, ok := probeCandidate(context.Background(), client, Candidate{BaseURL: "http://127.0.0.1:9095", Secret: "sec"}); !ok || v != "sing-box 1.14.4-openbox-72" {
		t.Fatalf("probe ok = %q, %v", v, ok)
	}
	if _, ok := probeCandidate(context.Background(), client, Candidate{BaseURL: "http://127.0.0.1:9095", Secret: "wrong"}); ok {
		t.Fatal("wrong secret must fail")
	}
}
