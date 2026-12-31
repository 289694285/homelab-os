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
