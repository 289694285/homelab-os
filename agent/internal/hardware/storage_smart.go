package hardware

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
)

// SmartAttr is a single ATA or NVMe S.M.A.R.T. attribute row.
type SmartAttr struct {
	ID     int    `json:"id,omitempty"`
	Name   string `json:"name"`
	Value  string `json:"value,omitempty"` // normalized, ATA only
	Worst  string `json:"worst,omitempty"`
	Thresh string `json:"thresh,omitempty"`
	Raw    string `json:"raw"`
	Failed bool   `json:"failed,omitempty"`
}

// SmartReport is the JSON response served for a drive's S.M.A.R.T. query.
type SmartReport struct {
	Disk   string      `json:"disk"`
	Device string      `json:"device,omitempty"`
	Model  string      `json:"model,omitempty"`
	Kind   string      `json:"kind,omitempty"` // nvme | ssd | hdd | usb
	State  string      `json:"state"`          // active | standby | unknown
	Attrs  []SmartAttr `json:"attrs"`
	ReadAt int64       `json:"readAt,omitempty"`
}

// SmartCache stores the most recent S.M.A.R.T. reading per disk.
type SmartCache struct {
	mu   sync.Mutex
	last map[string]SmartReport
}

// SmartDevices maps the console's disk IDs to the physical devices configured for this site.
func SmartDevices(site *config.SiteConfig) map[string]string {
	out := map[string]string{}
	primary, secondary := TrackedBlockDevices(site)
	if ctrl := nvmeControllerName(primary); ctrl != "" {
		out["nvme"] = "/dev/" + ctrl
	} else if primary != "" {
		out["nvme"] = "/dev/" + primary
	}
	if secondary != "" {
		out["sata"] = "/dev/" + secondary
	}
	return out
}

// SmartDeviceInfo describes one S.M.A.R.T.-capable disk for the console tab list.
type SmartDeviceInfo struct {
	ID     string `json:"id"`
	Device string `json:"device"`
	Model  string `json:"model,omitempty"`
	Kind   string `json:"kind"` // nvme | ssd | hdd | usb
}

// SmartDeviceInfos enumerates the disks that can be probed with smartctl.
// The console's SMART page always shows three fixed categories — NVMe, SSD,
// HDD — so a slot without a physical device comes back with an empty Device
// and the UI renders a placeholder. USB drives are appended only while one is
// actually plugged in, so unplugging hides the USB tab automatically.
func SmartDeviceInfos(site *config.SiteConfig) []SmartDeviceInfo {
	byKind := map[string][]SmartDeviceInfo{}
	seen := map[string]bool{}
	add := func(base string) {
		if base == "" || seen[base] {
			return
		}
		seen[base] = true
		kind := "ssd"
		switch {
		case strings.HasPrefix(base, "nvme"):
			kind = "nvme"
		case detectDiskTransport(base) == "USB":
			kind = "usb"
		case ReadTrim(filepath.Join("/sys/block", base, "queue/rotational")) == "1":
			kind = "hdd"
		}
		byKind[kind] = append(byKind[kind], SmartDeviceInfo{Device: "/dev/" + base, Model: readBlockModel(base, "")})
	}
	primary, secondary := TrackedBlockDevices(site)
	add(primary)
	add(secondary)
	for _, base := range usbStorageDisks(map[string]bool{}) {
		add(base)
	}
	out := []SmartDeviceInfo{}
	for _, kind := range []string{"nvme", "ssd", "hdd"} {
		list := byKind[kind]
		if len(list) == 0 {
			out = append(out, SmartDeviceInfo{ID: kind, Kind: kind}) // fixed empty slot
			continue
		}
		for i := range list {
			list[i].ID = kind
			list[i].Kind = kind
			if i > 0 {
				list[i].ID = fmt.Sprintf("%s-%d", kind, i+1)
			}
			out = append(out, list[i])
		}
	}
	for i := range byKind["usb"] {
		info := byKind["usb"][i]
		info.ID = "usb"
		if i > 0 {
			info.ID = fmt.Sprintf("usb-%d", i+1)
		}
		info.Kind = "usb"
		out = append(out, info)
	}
	return out
}

// ParseSmartAttrs parses ATA table lines, NVMe health lines, or SCSI SMART
// health lines (smartctl -d sat,auto -A on USB bridges) from smartctl output.
func ParseSmartAttrs(out string) []SmartAttr {
	attrs := []SmartAttr{}
	table, health, scsi := false, false, false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "ID#"):
			table = true
			continue
		case strings.HasPrefix(line, "SMART/Health Information"):
			health = true
			continue
		case strings.HasPrefix(line, "=== START OF READ SMART DATA SECTION ==="):
			scsi = true
			continue
		case line == "":
			table, scsi = false, false
			continue
		}
		if len(attrs) >= 96 {
			break
		}
		if table {
			f := strings.Fields(line)
			id, err := strconv.Atoi(f[0])
			if err != nil || len(f) < 10 {
				continue
			}
			attrs = append(attrs, SmartAttr{
				ID:     id,
				Name:   strings.ReplaceAll(f[1], "_", " "),
				Value:  f[3],
				Worst:  f[4],
				Thresh: f[5],
				Raw:    ClipText(strings.Join(f[9:], " "), 64),
				Failed: f[8] != "-",
			})
		} else if health || scsi {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(v) != "" {
				if scsi && !isScsiSmartKey(k) {
					continue
				}
				v = strings.TrimSpace(v)
				attrs = append(attrs, SmartAttr{
					Name:   ClipText(strings.TrimSpace(k), 48),
					Raw:    ClipText(v, 64),
					Failed: strings.Contains(strings.ToUpper(v), "FAILED"),
				})
			}
		}
	}
	return attrs
}

func isScsiSmartKey(k string) bool {
	switch strings.TrimSpace(k) {
	case "SMART Health Status", "Current Drive Temperature", "Drive Trip Temperature",
		"Temperature", "Available Spare", "Percentage Used", "Critical Warning",
		"Media and Data Integrity Errors", "Number of Error Information Log Entries":
		return true
	}
	return false
}

// ParseDrivePower interprets hdparm -C output into active, standby, or unknown.
func ParseDrivePower(out string) string {
	low := strings.ToLower(out)
	switch {
	case strings.Contains(low, "active/idle"):
		return "active"
	case strings.Contains(low, "standby"), strings.Contains(low, "sleeping"):
		return "standby"
	}
	return "unknown"
}

// SmartDeps supplies runtime dependencies for HandleSmart.
type SmartDeps struct {
	Cache           *SmartCache
	Devices         map[string]string        // legacy id -> device; see SmartDevices
	DeviceInfos     func() []SmartDeviceInfo // dynamic disk list; empty ?disk= returns it
	ProbeSlot       chan struct{}
	Run             ToolExecFunc
	ObserveSATAHeat func(temp float64)
}

// HandleSmart serves on-demand S.M.A.R.T. attributes without waking a sleeping SATA disk.
// Full attributes for a spinning disk are read only while it is already spinning.
// A GET without ?disk= returns the device list instead of a report.
func HandleSmart(w http.ResponseWriter, r *http.Request, deps SmartDeps) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	disk := r.URL.Query().Get("disk")
	if disk == "" {
		infos := []SmartDeviceInfo{}
		if deps.DeviceInfos != nil {
			infos = deps.DeviceInfos()
		}
		httpx.WriteJSON(w, map[string]any{"devices": infos})
		return
	}
	dev, kind, model := "", "", ""
	matched := false
	if deps.DeviceInfos != nil {
		for _, info := range deps.DeviceInfos() {
			if info.ID == disk {
				dev, kind, model = info.Device, info.Kind, info.Model
				matched = true
				break
			}
		}
	}
	if !matched {
		var ok bool
		if dev, ok = deps.Devices[disk]; ok {
			// Legacy id: derive the kind conservatively from the device node.
			matched = true
			switch {
			case strings.HasPrefix(dev, "/dev/nvme"):
				kind = "nvme"
			case DetectDiskTransport(strings.TrimPrefix(dev, "/dev/")) == "USB":
				kind = "usb"
			default:
				kind = "hdd"
			}
		}
	}
	if !matched {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid disk")
		return
	}
	if dev == "" {
		// Fixed category slot without a physical device behind it.
		httpx.WriteJSON(w, SmartReport{Disk: disk, Kind: kind, State: "unknown", Attrs: []SmartAttr{}})
		return
	}
	deps.Cache.mu.Lock()
	cached, hit := deps.Cache.last[disk]
	deps.Cache.mu.Unlock()
	fresh := hit && time.Since(time.UnixMilli(cached.ReadAt)) < 5*time.Minute
	if fresh && kind != "hdd" {
		httpx.WriteJSON(w, cached)
		return
	}
	if !TrySlot(deps.ProbeSlot) {
		WriteBusy(w, "已有检测在进行")
		return
	}
	defer func() { <-deps.ProbeSlot }()
	rep := SmartReport{Disk: disk, Device: dev, Model: model, Kind: kind, State: "active", Attrs: []SmartAttr{}}
	if kind == "hdd" {
		out, err := deps.Run(r.Context(), ToolCmd{Class: "probe", Name: "hdparm", Args: []string{"-C", dev}, Timeout: 3 * time.Second, MaxOut: 4096})
		rep.State = "unknown"
		if err == nil {
			rep.State = ParseDrivePower(string(out))
		}
		if rep.State != "active" {
			if hit {
				cached.State = rep.State
				httpx.WriteJSON(w, cached) // the last reading taken while it was spinning
				return
			}
			httpx.WriteJSON(w, rep)
			return
		}
		if fresh {
			cached.State = rep.State
			httpx.WriteJSON(w, cached)
			return
		}
	}
	prefix := []string{}
	if kind == "hdd" {
		prefix = []string{"-n", "standby"}
	}
	runSmart := func(flag string, extra ...string) ([]byte, error) {
		args := append(append([]string{}, extra...), prefix...)
		args = append(args, flag, dev)
		return deps.Run(r.Context(), ToolCmd{Class: "probe", Name: "smartctl", Args: args, Timeout: 10 * time.Second, MaxOut: 64 << 10})
	}
	// smartctl's exit status is a bit mask: the table can be valid on a non-zero exit.
	out, err := runSmart("-A")
	if r.Context().Err() != nil {
		return
	}
	rep.Attrs = ParseSmartAttrs(string(out))
	if len(rep.Attrs) == 0 && kind == "usb" {
		// Many USB-to-storage bridges report "Unknown USB bridge" with the
		// default probe; SAT auto + -a exposes SCSI SMART health/temperature.
		out2, err2 := runSmart("-a", "-d", "sat,auto")
		if r.Context().Err() != nil {
			return
		}
		if attrs2 := ParseSmartAttrs(string(out2)); len(attrs2) > 0 {
			out, err, rep.Attrs = out2, err2, attrs2
		}
	}
	if len(rep.Attrs) == 0 {
		if errors.Is(err, ErrToolBusy) {
			WriteBusy(w, "已有检测在进行")
			return
		}
		if kind == "usb" {
			rep.Attrs = []SmartAttr{{Name: "S.M.A.R.T.", Raw: "此 USB 设备不提供 S.M.A.R.T. 属性"}}
		} else {
			httpx.WriteAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "未读到 S.M.A.R.T. 属性")
			return
		}
	}
	if kind == "hdd" && deps.ObserveSATAHeat != nil {
		// Use only an already requested reading from an awake disk.
		for _, attr := range rep.Attrs {
			if attr.ID == 194 {
				fields := strings.Fields(attr.Raw)
				if len(fields) > 0 {
					if temp, e := strconv.ParseFloat(fields[0], 64); e == nil {
						deps.ObserveSATAHeat(temp)
					}
				}
				break
			}
		}
	}
	rep.ReadAt = time.Now().UnixMilli()
	deps.Cache.mu.Lock()
	if deps.Cache.last == nil {
		deps.Cache.last = map[string]SmartReport{}
	}
	deps.Cache.last[disk] = rep
	deps.Cache.mu.Unlock()
	httpx.WriteJSON(w, rep)
}
