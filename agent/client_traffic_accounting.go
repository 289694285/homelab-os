package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
)

// ClientTrafficAccounting measures real per-client cumulative traffic on the
// gateway using nftables counters in the forward hook. Ruijie eWeb APs do not
// publish per-station byte counters, so without this the console's "累计流量"
// column stayed empty for every device.
//
// Counters live in a dedicated inet table (never in fw4 or the policy table),
// with one anonymous counter rule per client IPv4 and direction. Bytes are
// accumulated into <data>/client-traffic.json keyed by MAC so the totals keep
// growing across rule rebuilds, IP lease changes and agent restarts.
const (
	acctTableName  = "homelab_acct"
	acctChainName  = "acct"
	acctPersistFile = "client-traffic.json"
)

func acctMAC(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

type acctBytes struct {
	Down uint64 `json:"down"`
	Up   uint64 `json:"up"`
}

type ClientTrafficAccounting struct {
	mu      sync.Mutex
	dataDir string
	totals  map[string]acctBytes // MAC -> cumulative bytes
	prev    map[string]acctBytes // "ip|down" / "ip|up" -> last nft counter bytes
	rules   string               // last applied rule signature
	lastRun time.Time
}

func newClientTrafficAccounting(dataDir string) *ClientTrafficAccounting {
	c := &ClientTrafficAccounting{
		dataDir: dataDir,
		totals:  map[string]acctBytes{},
		prev:    map[string]acctBytes{},
	}
	if dataDir != "" {
		b, err := os.ReadFile(filepath.Join(dataDir, acctPersistFile))
		if err == nil {
			var saved map[string]acctBytes
			if json.Unmarshal(b, &saved) == nil {
				for mac, v := range saved {
					c.totals[acctMAC(mac)] = v
				}
			}
		}
	}
	return c
}

// Sync refreshes the nftables rules for the current clients, accumulates the
// counter deltas and writes the measured totals back into clients.
func (c *ClientTrafficAccounting) Sync(clients []ClientTelemetry) {
	if c == nil || !installedRouter {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.lastRun) < 10*time.Second {
		c.applyTotals(clients)
		return
	}
	c.lastRun = time.Now()

	ipToMAC := map[string]string{}
	for _, cl := range clients {
		mac := acctMAC(cl.MAC)
		ip := strings.TrimSpace(cl.IP)
		parsed := net.ParseIP(ip)
		if mac == "" || parsed == nil || parsed.To4() == nil {
			continue
		}
		ipToMAC[ip] = mac
	}

	// One signature for the whole desired rule set; rebuild only on changes.
	ips := make([]string, 0, len(ipToMAC))
	for ip := range ipToMAC {
		ips = append(ips, ip)
	}
	sort.Strings(ips)
	var sb strings.Builder
	for _, ip := range ips {
		fmt.Fprintf(&sb, "%s:%s;", ip, ipToMAC[ip])
	}
	sig := sb.String()

	var script strings.Builder
	script.WriteString("add table inet " + acctTableName + "\n")
	script.WriteString("add chain inet " + acctTableName + " " + acctChainName +
		" { type filter hook forward priority 10 ; policy accept ; }\n")
	script.WriteString("add chain inet " + acctTableName + " acct_in" +
		" { type filter hook input priority 10 ; policy accept ; }\n")
	script.WriteString("add chain inet " + acctTableName + " acct_out" +
		" { type filter hook output priority 10 ; policy accept ; }\n")
	if sig != c.rules {
		for _, chain := range []string{acctChainName, "acct_in", "acct_out"} {
			script.WriteString("flush chain inet " + acctTableName + " " + chain + "\n")
		}
		for _, ip := range ips {
			fmt.Fprintf(&script, "add rule inet %s %s ip saddr %s counter\n", acctTableName, acctChainName, ip)
			fmt.Fprintf(&script, "add rule inet %s %s ip daddr %s counter\n", acctTableName, acctChainName, ip)
			// Proxy / gateway-terminated traffic never reaches the forward hook.
			fmt.Fprintf(&script, "add rule inet %s acct_in ip saddr %s counter\n", acctTableName, ip)
			fmt.Fprintf(&script, "add rule inet %s acct_out ip daddr %s counter\n", acctTableName, ip)
		}
	}
	if out, err := c.runNFT(script.String()); err != nil {
		// A failed rule update must never corrupt the accumulated bytes.
		log.Printf("client accounting: nft update failed: %v (%s)", err, strings.TrimSpace(string(out)))
		c.applyTotals(clients)
		return
	}
	if sig != c.rules {
		c.rules = sig
		// Flushing resets all kernel counters; the previous per-rule baselines
		// no longer correspond to the current rules.
		c.prev = map[string]acctBytes{}
	}

	raw, err := c.listNFTJSON()
	if err != nil {
		log.Printf("client accounting: nft list failed: %v", err)
		c.applyTotals(clients)
		return
	}
	cur := acctRuleBytes(raw)
	nextPrev := map[string]acctBytes{}
	for ip := range ipToMAC {
		down := cur[ip].Down
		up := cur[ip].Up
		prev := c.prev[ip]
		deltaDown := uint64(0)
		deltaUp := uint64(0)
		if down >= prev.Down {
			deltaDown = down - prev.Down
		} else {
			deltaDown = down // counter was recreated or rebooted
		}
		if up >= prev.Up {
			deltaUp = up - prev.Up
		} else {
			deltaUp = up
		}
		mac := ipToMAC[ip]
		v := c.totals[mac]
		v.Down += deltaDown
		v.Up += deltaUp
		c.totals[mac] = v
		nextPrev[ip] = acctBytes{Down: down, Up: up}
	}
	c.prev = nextPrev
	c.save()
	c.applyTotals(clients)
}

func (c *ClientTrafficAccounting) runNFT(script string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := sysx.Command(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	return cmd.CombinedOutput()
}

func (c *ClientTrafficAccounting) listNFTJSON() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return sysx.Command(ctx, "nft", "-j", "list", "table", "inet", acctTableName).Output()
}

func (c *ClientTrafficAccounting) save() {
	if c.dataDir == "" {
		return
	}
	path := filepath.Join(c.dataDir, acctPersistFile)
	b, err := json.Marshal(c.totals)
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func (c *ClientTrafficAccounting) applyTotals(clients []ClientTelemetry) {
	const gib = 1024 * 1024 * 1024
	for i := range clients {
		mac := acctMAC(clients[i].MAC)
		v, ok := c.totals[mac]
		if !ok {
			continue
		}
		// AP-supplied totals (Xiaomi trafficd) are preferred when present;
		// otherwise the kernel accounting fills the column with real bytes.
		// Keep 6 decimals so the console shows MB while totals are still small.
		if clients[i].TotalRxGB <= 0 && v.Down > 0 {
			clients[i].TotalRxGB = round6(float64(v.Down) / gib)
		}
		if clients[i].TotalTxGB <= 0 && v.Up > 0 {
			clients[i].TotalTxGB = round6(float64(v.Up) / gib)
		}
	}
}

type nftJSON struct {
	Nftables []struct {
		Chain *struct {
			Name string `json:"name"`
		} `json:"chain"`
		Rule *struct {
			Chain string `json:"chain"`
			Expr []struct {
				Match *struct {
					Op    string `json:"op"`
					Left  struct {
						Payload struct {
							Protocol string `json:"protocol"`
							Field    string `json:"field"`
						} `json:"payload"`
					} `json:"left"`
					Right string `json:"right"`
				} `json:"match"`
				Counter *struct {
					Bytes uint64 `json:"bytes"`
				} `json:"counter"`
			} `json:"expr"`
		} `json:"rule"`
	} `json:"nftables"`
}

func acctRuleBytes(raw []byte) map[string]acctBytes {
	res := map[string]acctBytes{}
	var parsed nftJSON
	if json.Unmarshal(raw, &parsed) != nil {
		return res
	}
	for _, obj := range parsed.Nftables {
		if obj.Rule == nil {
			continue
		}
		ip, dir, bytes := "", "", uint64(0)
		for _, expr := range obj.Rule.Expr {
			if expr.Match != nil && expr.Match.Op == "==" &&
				expr.Match.Left.Payload.Protocol == "ip" &&
				net.ParseIP(expr.Match.Right) != nil {
				ip = expr.Match.Right
				dir = expr.Match.Left.Payload.Field
			}
			if expr.Counter != nil {
				bytes = expr.Counter.Bytes
			}
		}
		if ip == "" {
			continue
		}
		v := res[ip]
		switch {
		case obj.Rule.Chain == "acct_in" && dir == "saddr":
			v.Up += bytes
		case obj.Rule.Chain == "acct_out" && dir == "daddr":
			v.Down += bytes
		case obj.Rule.Chain == acctChainName && dir == "daddr":
			v.Down += bytes
		case obj.Rule.Chain == acctChainName && dir == "saddr":
			v.Up += bytes
		}
		res[ip] = v
	}
	return res
}
