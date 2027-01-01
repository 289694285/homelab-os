package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/model"
	"homelab-agent/internal/safeops"
	"homelab-agent/internal/sysx"
)

const (
	MaxKnownDevices = 4096
	MaxNotices      = 24
	DevicesMaxSize  = 1 << 20
	// NoticeOfflineTTL forgets a pending new-device notice after the device has
	// been offline for this long, deleting every record kept for it.
	NoticeOfflineTTL = 48 * time.Hour
	// KnownOfflineTTL forgets a trusted device after it has been offline for
	// this long, deleting every record kept for it so a returning device is
	// discovered as new again.
	KnownOfflineTTL = 90 * 24 * time.Hour
	// noticeSeenPersistInterval limits how often last-seen is written to disk
	// while a pending or trusted device stays online.
	noticeSeenPersistInterval = 5 * time.Minute
)

// BackupCorruptFile renames a corrupt file aside with an optional label and cause.
func BackupCorruptFile(path, label string, cause error) string {
	reason := label
	if cause != nil {
		if reason != "" {
			reason = fmt.Sprintf("%s: %v", reason, cause)
		} else {
			reason = cause.Error()
		}
	}
	return sysx.BackupCorruptFile(path, reason)
}

var validRoles = map[string]bool{"main": true, "media": true, "iot": true, "guest": true}

// Notice describes an unknown device awaiting operator review.
type Notice struct {
	MAC       string `json:"mac"`
	IP        string `json:"ip,omitempty"`
	Name      string `json:"name"`
	SSID      string `json:"ssid,omitempty"`
	RandomMAC bool   `json:"randomMac"`
	FirstSeen int64  `json:"firstSeen,omitempty"`
	LastSeen  int64  `json:"lastSeen,omitempty"`
	Online    bool   `json:"online,omitempty"`
}

// ErrDeviceOnline rejects deleting a device that is currently online: its
// records would be recreated by the very next sample anyway.
var ErrDeviceOnline = errors.New("设备在线，无法删除")

// DeviceBook holds role labels, acknowledged devices, and unknown devices still
// waiting for a decision. It is descriptive data and lives with aliases, not
// with the recovery journal.
type DeviceBook struct {
	mu        sync.Mutex
	path      string
	corrupt   bool
	Seeded    bool              `json:"seeded"`
	Roles     map[string]string `json:"roles"`
	Known     map[string]int64  `json:"known"`
	Seen      map[string]int64  `json:"seen,omitempty"`    // last online time of trusted devices
	Pending   []Notice          `json:"pending,omitempty"` // at most MaxNotices
	announced map[string]bool   // audited once per address
	online    map[string]bool   // online set from the latest sample; never persisted
	unsaved   bool              // observations not on disk yet
	retryAt   time.Time
}

// NewDeviceBookAt loads control-devices.json from an exact file path (empty = in-memory).
func NewDeviceBookAt(path string) *DeviceBook {
	b := &DeviceBook{path: path, Roles: map[string]string{}, Known: map[string]int64{}, Seen: map[string]int64{}}
	if b.path == "" {
		return b
	}
	raw, err := os.ReadFile(b.path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("control-devices.json read failed (%s): %v; locking writes", b.path, err)
			b.corrupt = true
		}
		return b
	}
	if len(raw) >= DevicesMaxSize {
		BackupCorruptFile(b.path, "control-devices.json", fmt.Errorf("size %d exceeds 1 MiB limit", len(raw)))
		b.corrupt = true
		return b
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return b
	}
	var loaded struct {
		Seeded  bool              `json:"seeded"`
		Roles   map[string]string `json:"roles"`
		Known   map[string]int64  `json:"known"`
		Seen    map[string]int64  `json:"seen,omitempty"`
		Pending []Notice          `json:"pending,omitempty"`
	}
	if err := json.Unmarshal(raw, &loaded); err != nil {
		BackupCorruptFile(b.path, "control-devices.json", err)
		b.corrupt = true
		return b
	}
	b.Seeded = loaded.Seeded
	if loaded.Roles != nil {
		b.Roles = loaded.Roles
	}
	if loaded.Known != nil {
		b.Known = loaded.Known
	}
	if loaded.Seen != nil {
		b.Seen = loaded.Seen
	}
	b.Pending = loaded.Pending
	return b
}

// Corrupt reports whether the backing file was corrupt and writes are locked out.
func (b *DeviceBook) Corrupt() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.corrupt
}

// Path returns the backing file path.
func (b *DeviceBook) Path() string {
	return b.path
}

func (b *DeviceBook) saveLocked() error {
	if b.corrupt {
		return errors.New("control-devices.json 已损坏并备份，为防止覆盖历史设备角色已拒绝写入")
	}
	if b.path == "" {
		return nil
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return sysx.Replace(b.path, raw, 0o644, false)
}

// updateLocked applies change and persists it. Any failure leaves the book as it was.
func (b *DeviceBook) updateLocked(change func() error) error {
	roles, known, seen, pending := maps.Clone(b.Roles), maps.Clone(b.Known), maps.Clone(b.Seen), slices.Clone(b.Pending)
	err := change()
	if err == nil {
		err = b.saveLocked()
	}
	if err != nil {
		b.Roles, b.Known, b.Seen, b.Pending = roles, known, seen, pending
		return err
	}
	b.unsaved = false
	return nil
}

func (b *DeviceBook) setRoleLocked(mac, role string) error {
	if role == "" {
		delete(b.Roles, mac)
	} else {
		if _, ok := b.Roles[mac]; !ok && len(b.Roles) >= MaxKnownDevices {
			return errors.New("标签数量已达上限")
		}
		b.Roles[mac] = role
	}
	b.knowLocked(mac)
	return nil
}

// SetRole sets or clears a device's role label and acknowledges the device.
func (b *DeviceBook) SetRole(mac, role string) error {
	mac = UpperMAC(mac)
	if mac == "" || (role != "" && !validRoles[role]) {
		return errors.New("无效参数")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.updateLocked(func() error { return b.setRoleLocked(mac, role) })
}

func (b *DeviceBook) pendingLocked(mac string) int {
	for i := range b.Pending {
		if b.Pending[i].MAC == mac {
			return i
		}
	}
	return -1
}

// forgetLocked deletes every record kept for a device: role, known entry,
// pending notice (removed by the caller) and the in-memory announcement flag,
// so a device that returns later is discovered from scratch.
func (b *DeviceBook) forgetLocked(mac string) {
	delete(b.Roles, mac)
	delete(b.Known, mac)
	delete(b.Seen, mac)
	delete(b.announced, mac)
}

func (b *DeviceBook) knowLocked(mac string) {
	if i := b.pendingLocked(mac); i >= 0 {
		b.Pending = append(b.Pending[:i], b.Pending[i+1:]...)
	}
	if _, ok := b.Known[mac]; ok {
		return
	}
	if len(b.Known) >= MaxKnownDevices {
		oldest, at := "", int64(0)
		for m, ts := range b.Known {
			if _, labelled := b.Roles[m]; !labelled && (oldest == "" || ts < at) {
				oldest, at = m, ts
			}
		}
		delete(b.Known, oldest)
		delete(b.Seen, oldest)
	}
	b.Known[mac] = time.Now().Unix()
	b.Seen[mac] = time.Now().Unix()
}

// Trust acknowledges a MAC address, removes any pending notice for it and, when role
// is not empty, labels it in the same write.
func (b *DeviceBook) Trust(mac, role string) error {
	if mac = UpperMAC(mac); mac == "" || (role != "" && !validRoles[role]) {
		return errors.New("无效参数")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.updateLocked(func() error {
		if role != "" {
			return b.setRoleLocked(mac, role)
		}
		b.knowLocked(mac)
		return nil
	})
}

// Forget deletes every record kept for one device: its pending notice, role,
// known and last-seen entries. A device that returns later is discovered from
// scratch, exactly as if its records had aged out.
func (b *DeviceBook) Forget(mac string) error {
	mac = UpperMAC(mac)
	if mac == "" {
		return errors.New("无效参数")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.online[mac] {
		return ErrDeviceOnline
	}
	return b.updateLocked(func() error {
		if i := b.pendingLocked(mac); i >= 0 {
			b.Pending = append(b.Pending[:i], b.Pending[i+1:]...)
		}
		b.forgetLocked(mac)
		return nil
	})
}

// Untrust withdraws trust from one device: it leaves the known and seen sets,
// so its next appearance is discovered as a new device again. Role labels are
// kept, and unlike Forget it also applies to a device that is online.
func (b *DeviceBook) Untrust(mac string) error {
	mac = UpperMAC(mac)
	if mac == "" {
		return errors.New("无效参数")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.updateLocked(func() error {
		if _, ok := b.Known[mac]; !ok {
			return nil
		}
		delete(b.Known, mac)
		delete(b.Seen, mac)
		return nil
	})
}

// TrustedSet reports which MACs are currently trusted (acknowledged).
func (b *DeviceBook) TrustedSet() map[string]bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]bool, len(b.Known))
	for mac := range b.Known {
		out[mac] = true
	}
	return out
}

// Online reports whether the latest sample saw this device online.
func (b *DeviceBook) Online(mac string) bool {
	mac = UpperMAC(mac)
	if mac == "" {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.online[mac]
}

const deviceSaveRetry = 30 * time.Second

// saveObservedLocked persists what sampling found. A failed write is kept and
// retried by later samples, since the same devices are not reported as new again.
func (b *DeviceBook) saveObservedLocked(now time.Time) {
	if b.corrupt {
		return
	}
	if err := b.saveLocked(); err != nil {
		b.unsaved, b.retryAt = true, now.Add(deviceSaveRetry)
		log.Printf("control-devices.json save failed, retrying in %s: %v", deviceSaveRetry, err)
		return
	}
	b.unsaved = false
}

// RoleMap returns a snapshot copy of MAC -> role mappings.
func (b *DeviceBook) RoleMap() map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]string, len(b.Roles))
	for k, v := range b.Roles {
		out[k] = v
	}
	return out
}

// Notices returns pending unknown device notices ordered newest first.
func (b *DeviceBook) Notices() []Notice {
	b.mu.Lock()
	out := make([]Notice, 0, len(b.Pending))
	for _, n := range b.Pending {
		n.Online = b.online[n.MAC]
		out = append(out, n)
	}
	b.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return out[i].FirstSeen > out[j].FirstSeen })
	return out
}

func clientDisplayName(c model.ClientTelemetry) string {
	if s := strings.TrimSpace(c.Alias); s != "" {
		return s
	}
	if s := strings.TrimSpace(c.Hostname); s != "" {
		return s
	}
	if s := strings.TrimSpace(c.IP); s != "" {
		return s
	}
	return c.MAC
}

// ObserveDevices runs where the telemetry loop has just refreshed the client
// list, so a device that joins and leaves between two visits to the console
// is still noticed. It adds no sampling of its own and observes only: nothing
// here restricts a device.
func (c *ControlPlane) ObserveDevices(clients []model.ClientTelemetry) {
	if c == nil || c.Devices == nil {
		return
	}
	b := c.Devices
	b.mu.Lock()
	online := make(map[string]bool, len(clients))
	for _, cl := range clients {
		if cl.Online {
			if mac := UpperMAC(cl.MAC); mac != "" {
				online[mac] = true
			}
		}
	}
	b.online = online
	if !b.Seeded {
		// Wait for the first non-empty sample. An empty cold-start ARP/DHCP
		// list must not freeze an empty baseline or the next round marks
		// every existing client as new.
		if len(clients) == 0 {
			b.mu.Unlock()
			return
		}
		// Everything already on the network when this first runs is the baseline.
		for _, cl := range clients {
			if mac := UpperMAC(cl.MAC); mac != "" {
				b.knowLocked(mac)
			}
		}
		if c.deps.AuditInfo != nil {
			_, tracks := c.deps.AuditInfo("")
			for _, mac := range tracks {
				if m := UpperMAC(mac); m != "" && len(b.Known) < MaxKnownDevices {
					b.knowLocked(m)
				}
			}
		}
		b.Seeded = true
		b.saveObservedLocked(time.Now())
		b.mu.Unlock()
		return
	}
	now := time.Now()
	if b.unsaved && !now.Before(b.retryAt) {
		b.saveObservedLocked(now)
	}
	// Refresh last-seen for pending devices that are online, and forget those
	// that have been offline longer than NoticeOfflineTTL: the notice stops
	// showing and all records of the device are deleted.
	nowUnix := now.Unix()
	ttlSec := int64(NoticeOfflineTTL / time.Second)
	persistSec := int64(noticeSeenPersistInterval / time.Second)
	bookDirty := false
	// Refresh last-seen for trusted devices that are online, and forget those
	// that have been offline longer than KnownOfflineTTL: every record is
	// deleted so a returning device is discovered as new again. Devices known
	// from an older file start their countdown when first observed offline.
	knownTTLSec := int64(KnownOfflineTTL / time.Second)
	for mac := range b.Known {
		if online[mac] {
			if last := b.Seen[mac]; last == 0 || nowUnix-last >= persistSec {
				b.Seen[mac] = nowUnix
				bookDirty = true
			}
			continue
		}
		last := b.Seen[mac]
		if last == 0 {
			b.Seen[mac] = nowUnix
			bookDirty = true
			continue
		}
		if nowUnix-last > knownTTLSec {
			b.forgetLocked(mac)
			bookDirty = true
		}
	}
	kept := b.Pending[:0]
	for _, n := range b.Pending {
		if online[n.MAC] {
			if n.LastSeen == 0 || nowUnix-n.LastSeen >= persistSec {
				bookDirty = true
			}
			n.LastSeen = nowUnix
			kept = append(kept, n)
			continue
		}
		last := n.LastSeen
		if last == 0 {
			last = n.FirstSeen
		}
		if last == 0 {
			last = nowUnix
		}
		if nowUnix-last > ttlSec {
			b.forgetLocked(n.MAC)
			bookDirty = true
			continue
		}
		if n.LastSeen == 0 {
			n.LastSeen = last
		}
		kept = append(kept, n)
	}
	b.Pending = kept
	if bookDirty {
		b.saveObservedLocked(now)
	}
	// The usual sample has nothing new and ends here.
	var fresh []model.ClientTelemetry
	for _, cl := range clients {
		// readClients already normalizes MACs. The common path needs no parsing.
		if _, known := b.Known[cl.MAC]; known || !cl.Online {
			continue
		}
		mac := UpperMAC(cl.MAC)
		if mac == "" || (len(b.Pending) >= MaxNotices && b.announced[mac]) {
			continue
		}
		if _, ok := b.Known[mac]; ok || b.pendingLocked(mac) >= 0 {
			continue
		}
		cl.MAC = mac
		fresh = append(fresh, cl)
	}
	b.mu.Unlock()
	if len(fresh) == 0 {
		return
	}

	topo := c.Topology()
	randomNotice := c.deps.Policy6 != nil && c.deps.Policy6().AntiRandomMAC
	b.mu.Lock()
	defer b.mu.Unlock()
	dirty := false
	for _, cl := range fresh {
		mac := cl.MAC
		if _, ok := b.Known[mac]; ok || b.pendingLocked(mac) >= 0 {
			continue
		}
		if topo.IsImmune(mac) || cl.Alias != "" || cl.Model != "" || cl.FixedIP || b.Roles[mac] != "" {
			b.knowLocked(mac)
			dirty = true
			continue
		}
		n := Notice{MAC: mac, IP: cl.IP, Name: clientDisplayName(cl), SSID: cl.SSID, RandomMAC: IsRandomMAC(mac), LastSeen: time.Now().Unix()}
		if b.announced == nil {
			b.announced = map[string]bool{}
		}
		if !b.announced[mac] && len(b.announced) < MaxKnownDevices {
			b.announced[mac] = true
			title := "发现未确认设备"
			if randomNotice && n.RandomMAC {
				title = "发现使用私有 MAC 的陌生设备"
			}
			c.notify("device", mac, title, cl.Alias)
			c.recordAudit("device", "notice", "发现陌生设备 "+n.Name, map[string]string{"target": mac, "ip": n.IP})
		}
		// A full list keeps what it has: the rest wait in the audit log and are
		// picked up once a place is free, without rewriting the file each sample.
		if len(b.Pending) >= MaxNotices {
			continue
		}
		if c.deps.AuditInfo != nil {
			n.FirstSeen, _ = c.deps.AuditInfo(mac)
		}
		if n.FirstSeen == 0 {
			n.FirstSeen = time.Now().Unix()
		}
		b.Pending = append(b.Pending, n)
		dirty = true
	}
	if dirty {
		b.saveObservedLocked(time.Now())
	}
}

// DeviceStatus represents one restricted or guarded device in Status.
type DeviceStatus struct {
	MAC          string `json:"mac"`
	Name         string `json:"name"`
	IP           string `json:"ip,omitempty"`
	Mode         string `json:"mode"` // pause | lan | guard
	RemainingSec int64  `json:"remainingSec,omitempty"`
	EmergencySec int64  `json:"emergencySec,omitempty"`
	Since        int64  `json:"since,omitempty"`
}

// Status is the read-only control plane status snapshot.
type Status struct {
	Available  bool              `json:"available"`
	Armed      bool              `json:"armed"`
	Error      string            `json:"error,omitempty"`
	Conntrack  string            `json:"conntrack,omitempty"`
	Devices    []DeviceStatus    `json:"devices"`
	NewDevices []Notice          `json:"newDevices"`
	Roles      map[string]string `json:"roles"`
	Trusted    map[string]bool   `json:"trusted,omitempty"`
	Pending    *safeops.Pending  `json:"pending,omitempty"`
	Operator   Operator          `json:"operator"`
}

// Status never runs a command or waits for the kernel transaction slot.
func (c *ControlPlane) Status(op Operator) Status {
	st := Status{Available: c.Runner != nil, Armed: c.Armed(), Devices: []DeviceStatus{}, Operator: op}
	now := int64(c.uptime())
	c.Mu.Lock()
	// Expired entries are hidden here and removed by the expiry timer.
	em := map[string]int64{}
	for _, e := range c.St.Emergency {
		if left := Left(e.Deadline, now); left > 0 {
			em[e.MAC] = left
		}
	}
	limited := map[string]bool{}
	for _, e := range c.St.Entries {
		d := DeviceStatus{MAC: e.MAC, Mode: e.Mode, EmergencySec: em[e.MAC], Since: e.Since}
		if e.Deadline != 0 {
			if d.RemainingSec = Left(e.Deadline, now); d.RemainingSec <= 0 {
				continue
			}
		}
		limited[e.MAC] = true
		st.Devices = append(st.Devices, d)
	}
	for _, g := range c.St.Guard {
		if !limited[g] {
			st.Devices = append(st.Devices, DeviceStatus{MAC: g, Mode: "guard"})
		}
	}
	st.Error, st.Conntrack = c.errorLocked(), c.conntrack
	c.Mu.Unlock()

	if c.deps.Clients.Aliases != nil || c.deps.Clients.IPToName != nil || c.deps.Clients.MACToIPv4 != nil {
		c.withClientMaps(func(aliases, ipToName, _, macToIPv4 map[string]string) {
			for i := range st.Devices {
				d := &st.Devices[i]
				d.Name, d.IP = aliases[d.MAC], macToIPv4[d.MAC]
				if d.Name == "" {
					d.Name = ipToName[d.IP]
				}
				if d.Name == "" {
					d.Name = d.MAC
				}
			}
		})
	} else {
		for i := range st.Devices {
			if st.Devices[i].Name == "" {
				st.Devices[i].Name = st.Devices[i].MAC
			}
		}
	}
	if c.Devices != nil {
		st.NewDevices = c.Devices.Notices()
		st.Roles = c.Devices.RoleMap()
		st.Trusted = c.Devices.TrustedSet()
	}
	if c.deps.InstalledRouter {
		if store := safeops.Installed(nil); store.HasPending() {
			if p, err := store.Pending(); err == nil {
				st.Pending = &p
			}
		}
	}
	return st
}
