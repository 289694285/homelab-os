package main

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// clientIconKinds mirrors the DeviceKind union in src/types/network.ts: the
// glyphs the web UI can draw. A per-device icon override only accepts these.
var clientIconKinds = map[string]bool{
	"mac-mini": true, "macbook": true, "ipad": true, "watch": true, "iphone": true,
	"apple-tv": true, "homepod": true, "router-ap": true, "mesh-ap": true, "switch": true,
	"pc-tower": true, "laptop": true, "ethernet-adapter": true, "tv": true, "tv-box": true,
	"home-assistant": true, "smart-meter": true, "xiaomi-gateway": true, "xiaomi-central-hub": true, "aqara-hub": true,
	"rice-cooker": true, "circuit-breaker": true, "electric-blanket": true, "mosquito-liquid": true,
	"phone": true, "phone-xiaomi": true, "phone-huawei": true, "phone-samsung": true,
	"phone-oppo": true, "phone-vivo": true, "phone-pixel": true,
	"camera": true, "projector": true, "speaker": true, "speaker-screen": true,
	"ceiling-light": true, "ceiling-fan": true, "vacuum": true, "ac": true, "curtain": true,
	"kettle": true, "water-purifier": true, "range-hood": true, "clothes-airer": true,
	"towel-warmer": true, "smart-plug": true, "washer": true, "dryer": true, "refrigerator": true,
	"pedestal-fan": true, "air-purifier": true, "blender": true,
	"wall-switch": true, "wireless-switch": true, "light-strip": true, "downlight": true,
	"door-lock": true, "smart-toilet": true, "smart-scale": true, "window-sensor": true,
	"electronic-fence": true,
	"water-leak": true, "temp-sensor": true, "presence-sensor": true,
	"appliance": true, "smart-hub": true, "console": true, "iot": true,
}

func validClientIconKind(kind string) bool {
	kind = strings.ToLower(strings.TrimSpace(kind))
	return kind == "" || clientIconKinds[kind]
}

func clientIconsPath(dir string) string { return filepath.Join(dir, "client-icons.json") }

// loadClientIcons reads per-MAC icon overrides chosen in the UI. Like
// client-models.json it is local installation data kept next to aliases.json.
func loadClientIcons(dir string) map[string]string {
	b, err := os.ReadFile(clientIconsPath(dir))
	if err != nil {
		return nil
	}
	var byMAC map[string]string
	if json.Unmarshal(b, &byMAC) != nil {
		return nil
	}
	icons := make(map[string]string, len(byMAC))
	for key, kind := range byMAC {
		mac, merr := net.ParseMAC(strings.TrimSpace(key))
		if merr != nil || len(mac) != 6 {
			continue
		}
		kind = strings.ToLower(strings.TrimSpace(kind))
		if kind == "" || !validClientIconKind(kind) {
			continue
		}
		icons[strings.ToUpper(mac.String())] = kind
	}
	return icons
}

// setClientIcon stores (or clears, when kind is empty) a device's icon override.
// It is a free function so the Agent method budget stays untouched.
func setClientIcon(a *Agent, mac, kind string) error {
	if a == nil || a.life.cfg.DataDir == "" {
		return fmt.Errorf("no data dir")
	}
	a.clients.aliasMu.Lock()
	defer a.clients.aliasMu.Unlock()

	a.clients.mu.Lock()
	next := maps.Clone(a.clients.clientIcons)
	a.clients.mu.Unlock()
	if next == nil {
		next = make(map[string]string)
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		delete(next, mac)
	} else {
		next[mac] = kind
	}
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	path := clientIconsPath(a.life.cfg.DataDir)
	if len(next) == 0 {
		if rerr := os.Remove(path); rerr != nil && !os.IsNotExist(rerr) {
			log.Printf("client-icons: remove empty file failed: %v", rerr)
		}
	} else if err := atomicWriteFile(path, b, 0o644); err != nil {
		return err
	}
	a.clients.mu.Lock()
	a.clients.clientIcons = next
	a.clients.mu.Unlock()
	return nil
}
