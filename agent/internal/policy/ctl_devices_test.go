package policy

import (
	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// brokenBook has a parent path that is a file, so every write fails until repaired.
func brokenBook(t *testing.T) (*DeviceBook, func()) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	b := NewDeviceBookAt(filepath.Join(dir, "control-devices.json"))
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b.corrupt = false // loading reported the unreadable parent, not a corrupt book
	return b, func() {
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTrustFailureLeavesBookUnchanged(t *testing.T) {
	const mac = "02:00:00:00:00:21"
	b, repair := brokenBook(t)
	b.Pending = []Notice{{MAC: mac}}
	if b.Trust(mac, "iot") == nil || b.SetRole(mac, "iot") == nil {
		t.Fatal("expected the write to fail")
	}
	if len(b.Roles) != 0 || len(b.Known) != 0 || len(b.Pending) != 1 {
		t.Fatalf("failed write changed the book: %v %v %v", b.Roles, b.Known, b.Pending)
	}
	if b.Trust(mac, "no-such-role") == nil || len(b.Known) != 0 {
		t.Fatal("an invalid role must not acknowledge the device")
	}
	repair()
	if err := b.Trust(mac, "iot"); err != nil {
		t.Fatal(err)
	}
	got := NewDeviceBookAt(b.path)
	if got.Roles[mac] != "iot" || got.Known[mac] == 0 || len(got.Pending) != 0 {
		t.Fatalf("trust and role were not saved together: %+v", got)
	}
}

func TestForgetRemovesEveryRecord(t *testing.T) {
	const mac = "02:00:00:00:00:31"
	b, repair := brokenBook(t)
	b.Pending = []Notice{{MAC: mac}}
	b.Roles[mac], b.Known[mac], b.Seen[mac] = "iot", 1, 1
	b.announced = map[string]bool{mac: true}
	if b.Forget(mac) == nil {
		t.Fatal("expected the write to fail")
	}
	if len(b.Pending) != 1 || b.Roles[mac] != "iot" || b.Known[mac] == 0 || b.Seen[mac] == 0 {
		t.Fatal("failed write changed the book")
	}
	repair()
	if err := b.Forget(mac); err != nil {
		t.Fatal(err)
	}
	got := NewDeviceBookAt(b.path)
	if len(got.Pending) != 0 || got.Roles[mac] != "" || got.Known[mac] != 0 || got.Seen[mac] != 0 {
		t.Fatalf("records survived forget: %+v", got)
	}
	if _, ok := b.announced[mac]; ok {
		t.Fatal("announcement flag survived forget")
	}
	if err := b.Forget("not-a-mac"); err == nil {
		t.Fatal("an invalid address must be rejected")
	}
}

func TestUntrustKeepsRoleAndAllowsOnlineDevice(t *testing.T) {
	const mac = "02:00:00:00:00:33"
	b, repair := brokenBook(t)
	b.Roles[mac], b.Known[mac], b.Seen[mac] = "iot", 1, 1
	b.online = map[string]bool{mac: true}
	if err := b.Untrust(mac); err == nil {
		t.Fatal("expected the write to fail")
	}
	if b.Roles[mac] != "iot" || b.Known[mac] == 0 || b.Seen[mac] == 0 {
		t.Fatal("failed write changed the book")
	}
	repair()
	if err := b.Untrust(mac); err != nil {
		t.Fatal(err)
	}
	got := NewDeviceBookAt(b.path)
	if got.Known[mac] != 0 || got.Seen[mac] != 0 {
		t.Fatalf("trust survived untrust: %+v", got)
	}
	if got.Roles[mac] != "iot" {
		t.Fatalf("role label should survive untrust: %+v", got)
	}
	if b.TrustedSet()[mac] {
		t.Fatal("device should no longer be trusted")
	}
	if err := b.Untrust("not-a-mac"); err == nil {
		t.Fatal("an invalid address must be rejected")
	}
}

func TestForgetRefusesOnlineDevice(t *testing.T) {
	const mac = "02:00:00:00:00:32"
	b := NewDeviceBookAt("")
	b.Pending = []Notice{{MAC: mac}}
	b.online = map[string]bool{mac: true}
	if got := b.Notices(); len(got) != 1 || !got[0].Online {
		t.Fatalf("notice should report online: %+v", got)
	}
	if err := b.Forget(mac); err != ErrDeviceOnline {
		t.Fatalf("online forget = %v, want ErrDeviceOnline", err)
	}
	if len(b.Pending) != 1 {
		t.Fatal("online forget removed the notice")
	}
	b.online = map[string]bool{}
	if err := b.Forget(mac); err != nil {
		t.Fatalf("offline forget: %v", err)
	}
	if len(b.Pending) != 0 {
		t.Fatal("offline forget kept the notice")
	}
}

func TestObservedDevicesRetrySave(t *testing.T) {
	b, repair := brokenBook(t)
	b.Known["02:00:00:00:00:22"] = 1
	now := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.saveObservedLocked(now)
	if !b.unsaved || !b.retryAt.Equal(now.Add(deviceSaveRetry)) {
		t.Fatal("failed save must stay pending with a delay")
	}
	repair()
	b.saveObservedLocked(now.Add(deviceSaveRetry))
	if b.unsaved || NewDeviceBookAt(b.path).Known["02:00:00:00:00:22"] != 1 {
		t.Fatal("retry did not persist the observation")
	}
}

func TestTopologyProtectsConfiguredRescuePort(t *testing.T) {
	top := DefaultTopology(func() *config.SiteConfig { return &config.SiteConfig{RescuePort: 5443} })
	if !slices.Contains(top.MgmtPorts, 5443) {
		t.Fatalf("management ports %v do not include the rescue port", top.MgmtPorts)
	}
}

func TestPendingNoticeExpiresAfter48hOffline(t *testing.T) {
	c, _, _, aud := testControl(t, true)
	baseline := model.ClientTelemetry{MAC: tKid, IP: "192.0.2.77", Online: true, Hostname: "kid"}
	newbie := model.ClientTelemetry{MAC: "02:00:00:00:03:09", IP: "192.0.2.90", Online: true, Hostname: "iPhone"}
	c.ObserveDevices([]model.ClientTelemetry{baseline})
	c.ObserveDevices([]model.ClientTelemetry{baseline, newbie})
	got := c.Devices.Notices()
	if len(got) != 1 || got[0].MAC != newbie.MAC || got[0].LastSeen == 0 {
		t.Fatalf("notice not recorded with last seen: %+v", got)
	}

	// Offline for less than 48 hours: the notice stays.
	c.Devices.mu.Lock()
	c.Devices.Pending[0].LastSeen = time.Now().Add(-(NoticeOfflineTTL - time.Minute)).Unix()
	c.Devices.mu.Unlock()
	c.ObserveDevices([]model.ClientTelemetry{baseline})
	if got := c.Devices.Notices(); len(got) != 1 {
		t.Fatalf("notice expired before 48h offline: %+v", got)
	}

	// Offline beyond 48 hours: pending, known and role records are all deleted.
	c.Devices.mu.Lock()
	c.Devices.Roles[newbie.MAC] = "iot"
	c.Devices.Known[newbie.MAC] = 1
	c.Devices.Pending[0].LastSeen = time.Now().Add(-NoticeOfflineTTL - time.Minute).Unix()
	c.Devices.mu.Unlock()
	c.ObserveDevices([]model.ClientTelemetry{baseline})
	if got := c.Devices.Notices(); len(got) != 0 {
		t.Fatalf("notice survived 48h offline: %+v", got)
	}
	book := NewDeviceBookAt(c.Devices.Path())
	if len(book.Pending) != 0 || book.Known[newbie.MAC] != 0 || book.Roles[newbie.MAC] != "" {
		t.Fatalf("expired device records were kept: %+v", book)
	}
	if c.Devices.announced[newbie.MAC] {
		t.Fatal("expired device must be announced again if it returns")
	}

	// If the device returns later it is discovered from scratch.
	c.ObserveDevices([]model.ClientTelemetry{baseline, newbie})
	if got := c.Devices.Notices(); len(got) != 1 || got[0].MAC != newbie.MAC || got[0].LastSeen == 0 {
		t.Fatalf("returning device was not discovered again: %+v", got)
	}
	if n := strings.Count(aud.text(), "发现陌生设备"); n != 2 {
		t.Fatalf("returning device announced %d times, want 2", n)
	}
}

func TestTrustedDeviceForgottenAfter90dOffline(t *testing.T) {
	c, _, _, aud := testControl(t, true)
	baseline := model.ClientTelemetry{MAC: tKid, IP: "192.0.2.77", Online: true, Hostname: "kid"}
	tv := model.ClientTelemetry{MAC: "02:00:00:00:03:10", IP: "192.0.2.91", Online: true, Hostname: "TV"}
	c.ObserveDevices([]model.ClientTelemetry{baseline})
	c.ObserveDevices([]model.ClientTelemetry{baseline, tv})
	if got := c.Devices.Notices(); len(got) != 1 || got[0].MAC != tv.MAC {
		t.Fatalf("notice not recorded: %+v", got)
	}
	if err := c.Devices.Trust(tv.MAC, "media"); err != nil {
		t.Fatal(err)
	}

	// Offline for less than 90 days: the trusted device stays.
	c.Devices.mu.Lock()
	c.Devices.Seen[tv.MAC] = time.Now().Add(-(KnownOfflineTTL - 24*time.Hour)).Unix()
	c.Devices.mu.Unlock()
	c.ObserveDevices([]model.ClientTelemetry{baseline})
	if book := NewDeviceBookAt(c.Devices.Path()); book.Known[tv.MAC] == 0 || book.Roles[tv.MAC] != "media" {
		t.Fatalf("trusted device forgotten before 90d offline: %+v", book)
	}

	// Offline beyond 90 days: known, role and last-seen records are all deleted.
	c.Devices.mu.Lock()
	c.Devices.Seen[tv.MAC] = time.Now().Add(-KnownOfflineTTL - time.Minute).Unix()
	c.Devices.mu.Unlock()
	c.ObserveDevices([]model.ClientTelemetry{baseline})
	book := NewDeviceBookAt(c.Devices.Path())
	if book.Known[tv.MAC] != 0 || book.Roles[tv.MAC] != "" || book.Seen[tv.MAC] != 0 {
		t.Fatalf("trusted device records kept after 90d offline: %+v", book)
	}
	if c.Devices.announced[tv.MAC] {
		t.Fatal("forgotten trusted device must be announced again if it returns")
	}

	// If it returns later it is discovered as a new device again.
	c.ObserveDevices([]model.ClientTelemetry{baseline, tv})
	got := c.Devices.Notices()
	if len(got) != 1 || got[0].MAC != tv.MAC || got[0].LastSeen == 0 {
		t.Fatalf("returning trusted device was not discovered again: %+v", got)
	}
	if n := strings.Count(aud.text(), "发现陌生设备"); n != 2 {
		t.Fatalf("returning device announced %d times, want 2", n)
	}
}

func TestTrustedDeviceOnlineRefreshesSeen(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	baseline := model.ClientTelemetry{MAC: tKid, IP: "192.0.2.77", Online: true, Hostname: "kid"}
	tv := model.ClientTelemetry{MAC: "02:00:00:00:03:10", IP: "192.0.2.91", Online: true, Hostname: "TV"}
	c.ObserveDevices([]model.ClientTelemetry{baseline})
	c.ObserveDevices([]model.ClientTelemetry{baseline, tv})
	if err := c.Devices.Trust(tv.MAC, ""); err != nil {
		t.Fatal(err)
	}
	c.Devices.mu.Lock()
	c.Devices.Seen[tv.MAC] = time.Now().Add(-(KnownOfflineTTL - 24*time.Hour)).Unix()
	c.Devices.mu.Unlock()
	c.ObserveDevices([]model.ClientTelemetry{baseline, tv})
	book := NewDeviceBookAt(c.Devices.Path())
	if last := book.Seen[tv.MAC]; last < time.Now().Unix()-60 {
		t.Fatalf("online trusted device last seen was not refreshed: %d", last)
	}
	if len(book.Notices()) != 0 {
		t.Fatalf("trusted device is still pending: %+v", book.Notices())
	}
}

func TestPendingNoticeOnlineRefreshesLastSeen(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	baseline := model.ClientTelemetry{MAC: tKid, IP: "192.0.2.77", Online: true, Hostname: "kid"}
	newbie := model.ClientTelemetry{MAC: "02:00:00:00:03:09", IP: "192.0.2.90", Online: true, Hostname: "iPhone"}
	c.ObserveDevices([]model.ClientTelemetry{baseline})
	c.ObserveDevices([]model.ClientTelemetry{baseline, newbie})
	c.Devices.mu.Lock()
	c.Devices.Pending[0].LastSeen = time.Now().Add(-NoticeOfflineTTL - time.Hour).Unix()
	c.Devices.mu.Unlock()
	c.ObserveDevices([]model.ClientTelemetry{baseline, newbie})
	got := c.Devices.Notices()
	if len(got) != 1 || got[0].LastSeen < time.Now().Unix()-60 {
		t.Fatalf("online device was not refreshed: %+v", got)
	}
	if book := NewDeviceBookAt(c.Devices.Path()); len(book.Notices()) != 1 || book.Notices()[0].LastSeen < time.Now().Unix()-60 {
		t.Fatalf("refreshed last seen was not persisted: %+v", book.Notices())
	}
}
