package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Ruijie eWeb radio telemetry: the AP's eWeb JSON API exposes channel,
// channel-utilisation, noise floor and client counts through `ap_list`, while
// bandwidth / Wi-Fi generation come from the `wireless` config module. There is
// no over-the-air neighbour scan on this firmware, so neighbour counters stay
// 0; `radioInfo`'s obss_util (other-BSS channel airtime share) is reported via
// ObssUtilPct as the closest co-channel neighbour indicator.

const (
	ruijieAPListPayload     = `{"method":"devSta.get","params":{"module":"ap_list","noParse":true,"async":null,"remoteIp":false,"data":{"fromcache":"true","caller":"web"},"device":"pc"}}`
	ruijieWirelessPayload   = `{"method":"acConfig.get","params":{"module":"wireless","noParse":false,"async":null,"remoteIp":false,"data":{"groupId":"0"},"device":"pc"}}`
	ruijieRadioPowerPayload = `{"method":"devConfig.get","params":{"module":"radio","noParse":false,"async":null,"remoteIp":false,"data":{},"device":"pc"}}`
	ruijieRadioInfoPayload  = `{"method":"devSta.get","params":{"module":"radioInfo","noParse":true,"async":null,"remoteIp":false,"data":{"devType":"all","dataType":"timely"},"device":"pc"}}`
	ruijieUserListPayloadR  = `{"method":"devSta.get","params":{"module":"user_list","noParse":true,"async":null,"remoteIp":false,"data":{"devType":"all","dataType":"timely"},"device":"pc"}}`
)

type ruijieRadioPowerEntry struct {
	Type        flexString `json:"type"`
	RadioIndex  flexString `json:"radioIndex"`
	BeaconTxPwr flexString `json:"beacon_txpow"`
	Txpower     flexString `json:"txpower"`
}

type ruijieRadioInfoEntry struct {
	Band     flexString `json:"band"`
	ObssUtil flexString `json:"obss_util"`
	Chutil   flexString `json:"chutil"`
}

type ruijieAPListEntry struct {
	Channel     flexString `json:"channel"`
	Band        flexString `json:"band"`
	Chutil      flexString `json:"chutil"`
	Channf      flexString `json:"channf"`
	Txpower     flexString `json:"txpower"`
	StaNum      flexString `json:"staNum"`
	Serial      string     `json:"serialNumber"`
	Product     string     `json:"product"`
	DevModel    string     `json:"devModel"`
	DeviceType  string     `json:"deviceType"`
	MAC         string     `json:"mac"`
	IP          string     `json:"ip"`
	Hardware    string     `json:"hardware"`
	Software    string     `json:"software"`
	HostName    string     `json:"hostName"`
	NetworkName string     `json:"netwrokName"`
	Status      string     `json:"status"`
}

type ruijieWirelessRadioCfg struct {
	RadioIndex flexString `json:"radioIndex"`
	Type       flexString `json:"type"`
	Enable     flexString `json:"enable"`
	BandWidth  flexString `json:"bandWidth"`
	BwExtern   flexString `json:"bwExtern"`
}

type ruijieWirelessSSIDCfg struct {
	SSIDName       string     `json:"ssidName"`
	RelatedRadio   flexString `json:"relatedRadio"`
	Enable         flexString `json:"enable"`
	IsHidden       flexString `json:"ishidden"`
	EncryptionMode string     `json:"encryptionMode"`
	AxMode         flexString `json:"axMode"`
	BeMode         flexString `json:"beMode"`
}

func ruijieCallCmdRaw(ctx context.Context, base, sid, token, payload string) ([]byte, error) {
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
		return nil, fmt.Errorf("ruijie cmd: http %d", resp.StatusCode)
	}
	return raw, nil
}

func ruijieFetchCmd(ctx context.Context, target ruijieAPTarget, username, password, payload string) ([]byte, error) {
	sid, token, err := ruijieEnsureSession(ctx, target, username, password)
	if err == nil {
		if raw, callErr := ruijieCallCmdRaw(ctx, target.Base, sid, token, payload); callErr == nil {
			return raw, nil
		}
	}
	ruijieResetSession(target.ID)
	sid, token, err = ruijieEnsureSession(ctx, target, username, password)
	if err != nil {
		return nil, err
	}
	return ruijieCallCmdRaw(ctx, target.Base, sid, token, payload)
}

func splitRuijieCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.TrimSpace(p)
	}
	return out
}

func ruijieCSVAt(parts []string, i int) string {
	if i < 0 || i >= len(parts) {
		return ""
	}
	return parts[i]
}

func ruijieBandLabel(raw string) string {
	l := strings.ToLower(strings.TrimSpace(raw))
	if strings.Contains(l, "2.4") || strings.Contains(l, "2g") {
		return "2.4 GHz"
	}
	return "5 GHz"
}

// ruijieMaxRateMbps maps bandwidth + Wi-Fi generation to the 2x2 peak PHY rate
// per band (EAP262(E) is 2x2 AX: 574 Mbps @2.4G / 1201 Mbps @5G at 40/80 MHz).
func ruijieMaxRateMbps(widthMhz int, ax, be bool) float64 {
	if widthMhz <= 0 {
		return 0
	}
	var table map[int]float64
	switch {
	case be:
		table = map[int]float64{20: 688, 40: 1376, 80: 2882, 160: 5765}
	case ax:
		table = map[int]float64{20: 287, 40: 574, 80: 1201, 160: 2402}
	default:
		table = map[int]float64{20: 144, 40: 300, 80: 867, 160: 1733}
	}
	return table[widthMhz]
}

func ruijieFreqGHz(ch int) string {
	mhz := wifiChannelToFreqMHz(ch)
	if mhz <= 0 {
		return ""
	}
	return fmt.Sprintf("%.3f GHz", float64(mhz)/1000.0)
}

// fetchRuijieAPRadios reads per-radio telemetry from the primary Ruijie AP.
func fetchRuijieAPRadios(parent context.Context) ([]RadioTelemetry, bool) {
	target, ok := ruijiePrimaryTarget()
	if !ok {
		// Console-added APs are never "primary"; use the first eWeb target instead.
		if targets := ruijieAPTargets(); len(targets) > 0 {
			target, ok = targets[0], true
		}
	}
	if !ok {
		return nil, false
	}
	return fetchRuijieAPRadiosFor(parent, target)
}

// fetchRuijieAPRadiosFor reads per-radio telemetry from one Ruijie eWeb AP.
func fetchRuijieAPRadiosFor(parent context.Context, target ruijieAPTarget) ([]RadioTelemetry, bool) {
	base, username, password, ok := ruijieTargetConfig(target)
	if !ok || base == "" {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()

	// 1) ap_list: channel / noise floor / client count per radio.
	apRaw, err := ruijieFetchCmd(ctx, target, username, password, ruijieAPListPayload)
	if err != nil {
		ruijieLogFailure(err)
		ruijieNoteError(target.ID, err)
		return nil, false
	}
	var apResp struct {
		Code int `json:"code"`
		Data *struct {
			List []ruijieAPListEntry `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(apRaw, &apResp); err != nil || apResp.Data == nil || len(apResp.Data.List) == 0 {
		ruijieNoteError(target.ID, fmt.Errorf("ruijie ap_list: empty response"))
		return nil, false
	}
	entry := apResp.Data.List[0]

	// 2) wireless config: SSID names, bandwidth and Wi-Fi generation.
	var radioCfgs []ruijieWirelessRadioCfg
	var ssidCfgs []ruijieWirelessSSIDCfg
	if wRaw, wErr := ruijieFetchCmd(ctx, target, username, password, ruijieWirelessPayload); wErr == nil {
		var wResp struct {
			Code int `json:"code"`
			Data *struct {
				RadioList []ruijieWirelessRadioCfg `json:"radioList"`
				SSIDList  []ruijieWirelessSSIDCfg  `json:"ssidList"`
			} `json:"data"`
		}
		if json.Unmarshal(wRaw, &wResp) == nil && wResp.Data != nil {
			radioCfgs = wResp.Data.RadioList
			ssidCfgs = wResp.Data.SSIDList
		}
	}

	// 2b) radio config: beacon_txpow is the actual per-radio EIRP in dBm
	// (txpower in ap_list is only a percentage of max).
	radioPwr := map[string]int{}
	if pRaw, pErr := ruijieFetchCmd(ctx, target, username, password, ruijieRadioPowerPayload); pErr == nil {
		var pResp struct {
			Code int `json:"code"`
			Data *struct {
				RadioList []ruijieRadioPowerEntry `json:"radioList"`
			} `json:"data"`
		}
		if json.Unmarshal(pRaw, &pResp) == nil && pResp.Data != nil {
			for _, rp := range pResp.Data.RadioList {
				dbm := parseRuijieLeadingInt(string(rp.BeaconTxPwr))
				if dbm > 0 {
					radioPwr[ruijieBandLabel(string(rp.Type))] = dbm
				}
			}
		}
	}

	// 2c) radioInfo: obss_util is the share of airtime used by other BSSs on
	// (or overlapping) the channel. No per-neighbour list is exposed by this
	// firmware, so this is used as the co-channel neighbour load indicator.
	obss := map[string]int{}
	if rRaw, rErr := ruijieFetchCmd(ctx, target, username, password, ruijieRadioInfoPayload); rErr == nil {
		var rResp struct {
			Code int                             `json:"code"`
			Data map[string]ruijieRadioInfoEntry `json:"data"`
		}
		if json.Unmarshal(rRaw, &rResp) == nil && rResp.Data != nil {
			for _, ri := range rResp.Data {
				band := ruijieBandLabel(string(ri.Band))
				if v := parseRuijieLeadingInt(string(ri.ObssUtil)); v > 0 {
					obss[band] = v
				}
			}
		}
	}

	// 3) user_list: per-band wireless client counts.
	count24, count5 := 0, 0
	if uRaw, uErr := ruijieFetchCmd(ctx, target, username, password, ruijieUserListPayloadR); uErr == nil {
		var uResp struct {
			Code int `json:"code"`
			Data *struct {
				List []ruijieClientEntry `json:"list"`
			} `json:"data"`
		}
		if json.Unmarshal(uRaw, &uResp) == nil && uResp.Data != nil {
			for _, c := range uResp.Data.List {
				band := ruijieClientBand(c)
				if band == "5g" {
					count5++
				} else {
					count24++
				}
			}
		}
	}

	bands := splitRuijieCSV(string(entry.Band))
	channels := splitRuijieCSV(string(entry.Channel))
	channf := splitRuijieCSV(string(entry.Channf))

	radios := make([]RadioTelemetry, 0, len(bands))
	for i, bandRaw := range bands {
		ch := parseRuijieLeadingInt(ruijieCSVAt(channels, i))
		band := ruijieBandLabel(bandRaw)
		if ch > 14 {
			band = "5 GHz"
		} else if ch >= 1 && ch <= 14 {
			band = "2.4 GHz"
		}

		// Match the radio config entry by band type (2.4G / 5G).
		var rcfg *ruijieWirelessRadioCfg
		for j := range radioCfgs {
			if ruijieBandLabel(string(radioCfgs[j].Type)) == band {
				rcfg = &radioCfgs[j]
				break
			}
		}

		ssid := ""
		ax, be := false, false
		widthMhz := 0
		if rcfg != nil {
			widthMhz = parseRuijieLeadingInt(string(rcfg.BandWidth))
			for _, s := range ssidCfgs {
				rr := strings.TrimSpace(string(s.RelatedRadio))
				if rr == "" || rcfg.RadioIndex == "" || rr != strings.TrimSpace(string(rcfg.RadioIndex)) {
					continue
				}
				if !strings.EqualFold(strings.TrimSpace(string(s.Enable)), "true") && string(s.Enable) != "" {
					continue
				}
				if ssid == "" {
					ssid = s.SSIDName
				}
				if strings.EqualFold(string(s.AxMode), "true") {
					ax = true
				}
				if strings.EqualFold(string(s.BeMode), "true") {
					be = true
				}
			}
			if widthMhz == 0 {
				widthMhz = parseRuijieLeadingInt(string(rcfg.BwExtern))
			}
		}

		// TxPowerDbm comes from the radio config's beacon_txpow (actual dBm),
		// not from the ap_list txpower percentage.
		noise := 0
		if i < len(channf) {
			noise = parseRuijieLeadingInt(channf[i])
		}
		clients := count24
		iface := "ruijie-24g"
		if band == "5 GHz" {
			clients = count5
			iface = "ruijie-5g"
		}

		radios = append(radios, RadioTelemetry{
			Iface:             iface,
			SSID:              ssid,
			Band:              band,
			Channel:           ch,
			FreqGHz:           ruijieFreqGHz(ch),
			WidthMHz:          widthMhz,
			TxPowerDbm:        radioPwr[band],
			NoiseFloorDbm:     noise,
			MaxRateMbps:       ruijieMaxRateMbps(widthMhz, ax, be),
			ClientsCount:      clients,
			ObssUtilPct:       obss[band],
			StrongestDbm:      0,
			CoChannelExternal: 0,
			StrongNeighbors:   0,
		})
	}
	if len(radios) == 0 {
		return nil, false
	}
	ruijieNoteOK(target.ID, ruijieBuildAPInfo(entry, radioCfgs, ssidCfgs))
	return radios, true
}

// ruijieFetchAPInfoFor fetches just the non-sensitive AP summary (identity,
// firmware and SSID list) for one AP; used to backfill secondary APs.
func ruijieFetchAPInfoFor(ctx context.Context, target ruijieAPTarget, username, password string) (*RuijieAPInfo, error) {
	apRaw, err := ruijieFetchCmd(ctx, target, username, password, ruijieAPListPayload)
	if err != nil {
		return nil, err
	}
	var apResp struct {
		Code int `json:"code"`
		Data *struct {
			List []ruijieAPListEntry `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(apRaw, &apResp); err != nil || apResp.Data == nil || len(apResp.Data.List) == 0 {
		return nil, fmt.Errorf("ruijie ap_list: empty response")
	}
	var radioCfgs []ruijieWirelessRadioCfg
	var ssidCfgs []ruijieWirelessSSIDCfg
	if wRaw, wErr := ruijieFetchCmd(ctx, target, username, password, ruijieWirelessPayload); wErr == nil {
		var wResp struct {
			Code int `json:"code"`
			Data *struct {
				RadioList []ruijieWirelessRadioCfg `json:"radioList"`
				SSIDList  []ruijieWirelessSSIDCfg  `json:"ssidList"`
			} `json:"data"`
		}
		if json.Unmarshal(wRaw, &wResp) == nil && wResp.Data != nil {
			radioCfgs = wResp.Data.RadioList
			ssidCfgs = wResp.Data.SSIDList
		}
	}
	return ruijieBuildAPInfo(apResp.Data.List[0], radioCfgs, ssidCfgs), nil
}

// ruijieBuildAPInfo keeps only the fields the console displays; SSID passphrases
// and other credentials stay inside the collector.
func ruijieBuildAPInfo(entry ruijieAPListEntry, radioCfgs []ruijieWirelessRadioCfg, ssidCfgs []ruijieWirelessSSIDCfg) *RuijieAPInfo {
	model := strings.TrimSpace(entry.DevModel)
	if model == "" {
		model = strings.TrimSpace(entry.DeviceType)
	}
	bandByRadio := make(map[string]string, len(radioCfgs))
	for _, rc := range radioCfgs {
		idx := strings.TrimSpace(string(rc.RadioIndex))
		if idx != "" {
			bandByRadio[idx] = ruijieBandLabel(string(rc.Type))
		}
	}
	info := &RuijieAPInfo{
		Model:       model,
		Product:     strings.TrimSpace(entry.Product),
		Serial:      strings.TrimSpace(entry.Serial),
		Hardware:    strings.TrimSpace(entry.Hardware),
		Firmware:    strings.TrimSpace(entry.Software),
		MAC:         strings.ToUpper(strings.TrimSpace(entry.MAC)),
		IP:          strings.TrimSpace(entry.IP),
		Hostname:    strings.TrimSpace(entry.HostName),
		NetworkName: strings.TrimSpace(entry.NetworkName),
		Status:      strings.TrimSpace(entry.Status),
		ClientCount: parseRuijieLeadingInt(string(entry.StaNum)),
	}
	for _, sc := range ssidCfgs {
		name := strings.TrimSpace(sc.SSIDName)
		if name == "" {
			continue
		}
		enabled := string(sc.Enable) == "" || strings.EqualFold(strings.TrimSpace(string(sc.Enable)), "true")
		info.SSIDs = append(info.SSIDs, RuijieSSIDInfo{
			Name:     name,
			Band:     bandByRadio[strings.TrimSpace(string(sc.RelatedRadio))],
			Enabled:  enabled,
			Hidden:   strings.EqualFold(strings.TrimSpace(string(sc.IsHidden)), "true"),
			Security: strings.TrimSpace(sc.EncryptionMode),
		})
	}
	return info
}

func ruijieClientBand(e ruijieClientEntry) string {
	lb := strings.ToLower(strings.TrimSpace(e.Band))
	ch := parseRuijieLeadingInt(string(e.Channel))
	switch {
	case strings.Contains(lb, "2.4") || strings.Contains(lb, "2g"):
		return "2.4g"
	case strings.Contains(lb, "5"):
		return "5g"
	case ch > 14:
		return "5g"
	case ch >= 1 && ch <= 14:
		return "2.4g"
	}
	return "5g"
}
