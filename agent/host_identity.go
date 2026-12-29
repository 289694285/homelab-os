package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// hostIdentity describes what this gateway actually runs on. The console must
// never claim a specific off-the-shelf model (e.g. an N150 box) when the
// machine is a different board.
type hostIdentity struct {
	Model     string
	CPUModel  string
	NICModel  string
	OSVersion string
}

func detectHostIdentity() hostIdentity {
	cpuModel, cpuHint := detectCPUModel()
	return hostIdentity{
		Model:     detectHostModel(cpuHint),
		CPUModel:  cpuModel,
		NICModel:  detectNICSummary(),
		OSVersion: detectOSVersion(),
	}
}

// detectOSVersion prefers PRETTY_NAME from os-release. Some firmware packs
// rewrite DISTRIB_DESCRIPTION to a vendor string ("Packaged by ...") which is
// not a useful version, so DISTRIB_ID + DISTRIB_RELEASE is the fallback.
func detectOSVersion() string {
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
				if s := strings.Trim(strings.TrimSpace(v), `"'`); s != "" {
					return s
				}
			}
		}
	}
	kv := map[string]string{}
	if b, err := os.ReadFile("/etc/openwrt_release"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				kv[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
			}
		}
	}
	if id := kv["DISTRIB_ID"]; id != "" {
		if rel := kv["DISTRIB_RELEASE"]; rel != "" {
			return id + " " + rel
		}
		return id
	}
	if desc := kv["DISTRIB_DESCRIPTION"]; desc != "" {
		return desc
	}
	return ""
}

func detectCPUModel() (model string, hint string) {
	raw := ""
	threads := 0
	physCores := 0
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			switch k {
			case "model name":
				if raw == "" {
					raw = v
				}
			case "processor":
				threads++
			case "cpu cores":
				if physCores == 0 {
					physCores, _ = strconv.Atoi(v)
				}
			}
		}
	}
	if raw == "" {
		return "", ""
	}
	clean := raw
	for _, junk := range []string{"(R)", "(TM)", "(r)", "(tm)"} {
		clean = strings.ReplaceAll(clean, junk, "")
	}
	if i := strings.Index(clean, "@"); i > 0 {
		clean = strings.TrimSpace(clean[:i])
	}
	clean = strings.ReplaceAll(clean, " CPU", "")
	clean = strings.Join(strings.Fields(clean), " ")
	if threads <= 0 {
		threads = runtime.NumCPU()
	}
	if physCores <= 0 || physCores > threads {
		physCores = threads
	}
	fields := strings.Fields(clean)
	if len(fields) > 0 {
		hint = fields[len(fields)-1]
	}
	return fmt.Sprintf("%s (%dC / %dT)", clean, physCores, threads), hint
}

func isPlaceholderModel(s string) bool {
	u := strings.ToLower(strings.TrimSpace(s))
	if u == "" || u == "none" || u == "n/a" || u == "unknown" {
		return true
	}
	for _, p := range []string{
		"default string",
		"system product name",
		"to be filled by o.e.m",
		"to be filled by oem",
		"not specified",
		"not applicable",
		"o.e.m.",
	} {
		if strings.Contains(u, p) {
			return true
		}
	}
	return false
}

func detectHostModel(cpuHint string) string {
	paths := []string{
		"/sys/class/dmi/id/product_name",
		"/sys/class/dmi/id/board_name",
		"/sys/class/dmi/id/product_version",
		"/tmp/sysinfo/model",
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		s := strings.TrimSpace(strings.Trim(string(b), "\x00"))
		if !isPlaceholderModel(s) {
			return strings.Join(strings.Fields(s), " ")
		}
	}
	if cpuHint != "" {
		return cpuHint + " 网关"
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x86_64"
	}
	return arch + " 网关"
}

var pciNICLabels = map[string]string{
	"10EC:8168": "Realtek RTL8111/8168",
	"10EC:8125": "Realtek RTL8125",
	"8086:15BC": "Intel I219-V",
	"8086:15F3": "Intel I225-V",
	"8086:15F2": "Intel I225-V",
	"8086:125B": "Intel I225-V",
	"8086:125C": "Intel I226-V",
	"8086:125D": "Intel I226-V",
	"8086:1533": "Intel I210",
	"8086:10D3": "Intel 82574L",
	"1D6A:0001": "Aquantia AQC107",
}

// detectNICSummary lists the physical wired NICs from sysfs, e.g.
// "Realtek RTL8111/8168 × 2". Virtual interfaces without a device node are
// skipped, so bridges and VLANs never inflate the count.
func detectNICSummary() string {
	entries, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return ""
	}
	counts := map[string]int{}
	order := []string{}
	for _, e := range entries {
		name := e.Name()
		if name == "lo" {
			continue
		}
		base := filepath.Join("/sys/class/net", name)
		if _, err := os.Stat(filepath.Join(base, "device")); err != nil {
			continue
		}
		label := ""
		driver := ""
		if b, err := os.ReadFile(filepath.Join(base, "device", "uevent")); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(line, "PCI_ID="); ok {
					label = pciNICLabels[strings.ToUpper(strings.TrimSpace(v))]
				}
				if v, ok := strings.CutPrefix(line, "DRIVER="); ok {
					driver = strings.TrimSpace(v)
				}
			}
		}
		if label == "" && driver != "" {
			label = strings.ToUpper(driver[:1]) + driver[1:]
		}
		if label == "" {
			label = "有线网卡"
		}
		if counts[label] == 0 {
			order = append(order, label)
		}
		counts[label]++
	}
	if len(order) == 0 {
		return ""
	}
	parts := make([]string, 0, len(order))
	for _, label := range order {
		parts = append(parts, fmt.Sprintf("%s × %d", label, counts[label]))
	}
	return strings.Join(parts, " / ")
}
