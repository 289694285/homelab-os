package hardware

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
)

var ioTestSite = &config.SiteConfig{StorageMounts: config.StorageMountsConfig{
	PrimaryBlock: "/dev/nvme0n1p4", SecondaryBlock: "/dev/sda2",
}}

func TestHardwareIO(t *testing.T) {
	root := t.TempDir()
	write := func(path, value string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	usb := func(path, value string) { write("bus/usb/devices/"+path, value) }
	usb("usb5/product", "USB/IP Virtual Host Controller")
	usb("5-1/speed", "480")
	usb("usb3/product", "xHCI Host Controller")
	usb("usb4/product", "xHCI Host Controller")
	usb("3-2/speed", "480")
	usb("3-2/product", "Keyboard")
	usb("3-2/3-2:1.0/bInterfaceClass", "03")
	usb("3-2:1.0/speed", "480")
	// Soldered onboard audio/HID chip: firmware marks the port non-removable.
	usb("3-8/speed", "12")
	usb("3-8/manufacturer", "CSCTEK")
	usb("3-8/product", "USB Audio and HID")
	usb("3-8/idVendor", "0573")
	usb("3-8/idProduct", "1573")
	usb("3-8/removable", "fixed")
	usb("3-8/devnum", "3")
	usb("3-8/3-8:1.0/bInterfaceClass", "01")
	usb("3-8/3-8:1.3/bInterfaceClass", "03")
	for k, v := range map[string]string{
		"speed": "5000", "manufacturer": "ACME", "product": "SSD",
		"idVendor": "1234", "idProduct": "ab12", "bMaxPower": "896mA",
		"devnum": "5", "4-1:1.0/host2/target2:0:0/2:0:0:0/block/sdb/dev": "8:16",
	} {
		usb("4-1/"+k, v)
	}
	write("class/drm/card0-HDMI-A-1/status", "connected")
	write("class/drm/card0-DP-1/status", "disconnected")
	write("class/tty/ttyS0/type", "4")
	write("class/tty/ttyS0/console", "N")
	write("class/net/eth3/brport/port_no", "0x7")
	write("class/net/br-lan/brforward", string([]byte{0x02, 0x00, 2, 3, 4, 5, 7, 0, 0, 0, 0, 0, 0, 0, 0, 0}))
	stats := func(s string) {
		for _, id := range []string{"sdb", "nvme0n1", "sda"} {
			write("block/"+id+"/stat", s)
		}
	}
	stats("1 0 10 0 1 0 20 0")
	var c IOCollector
	c.root = root
	now := time.Now()
	h := c.Sample(ioTestSite, now)
	if h.HDMI != "connected" || h.DP != "disconnected" || h.Console != "ttyS0" || h.ConsoleActive == nil || *h.ConsoleActive || h.LANPorts["02:00:02:03:04:05"] != "ETH3" {
		t.Fatal(h)
	}
	for _, slots := range [][]model.USBSlot{h.USB2Slots, h.USB3Slots} {
		if len(slots) != 2 || slots[0].State != "connected" || slots[1].State != "empty" {
			t.Fatal(slots)
		}
	}
	if len(h.USBDevices) != 3 || h.USBDevices[0].DeviceClass != "hid" || h.DiskActiveMBs != nil {
		t.Fatal(h)
	}
	onboard := h.USBDevices[1]
	if !onboard.Onboard || onboard.PortLabel != "" || onboard.RootPort != "8" || onboard.Name != "CSCTEK USB Audio and HID" || onboard.SpeedMbps != 12 {
		t.Fatal(onboard)
	}
	d := h.USBDevices[2]
	if d.BlockDevice != "sdb" || d.DeviceClass != "storage" || d.Name != "ACME SSD" || d.Bus != 4 || d.DevPath != "1" || d.RootPort != "1" || d.Onboard || d.SpeedMbps != 5000 || d.PortLabel != "USB 3.0 #1" || d.MaxPowerMa == nil || *d.MaxPowerMa != 896 || d.ReadMBs != nil {
		t.Fatal(d)
	}
	if h.USB2Slots[1].State != "empty" {
		t.Fatal("onboard USB device must not occupy a front-panel slot")
	}
	stats("1 0 2010 0 1 0 4020 0")
	h = c.Sample(ioTestSite, now.Add(2*time.Second))
	d = h.USBDevices[2]
	if d.ReadMBs == nil || *d.ReadMBs != 0.512 || *d.WriteMBs != 1.024 || *h.DiskActiveMBs != 3.072 {
		t.Fatal(h)
	}
	stats("1 0 1 0 1 0 1 0")
	h = c.Sample(ioTestSite, now.Add(4*time.Second))
	if h.DiskActiveMBs != nil || h.USBDevices[2].ReadMBs != nil {
		t.Fatal("counter reset")
	}
	if err := os.RemoveAll(filepath.Join(root, "bus/usb/devices/4-1")); err != nil {
		t.Fatal(err)
	}
	h = c.Sample(ioTestSite, now.Add(12*time.Second))
	if h.DiskActiveMBs != nil || h.USB3Slots[0].State != "empty" || len(h.USBDevices) != 2 || !h.USBDevices[1].Onboard {
		t.Fatal(h)
	}
}

func TestHardwareIODetectsPhysicalUSBPorts(t *testing.T) {
	root := t.TempDir()
	write := func(path, value string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bus/usb/devices/usb1/busnum", "1")
	write("bus/usb/devices/usb1/speed", "480")
	write("bus/usb/devices/usb2/busnum", "2")
	write("bus/usb/devices/usb2/speed", "5000")
	for i := 1; i <= 6; i++ {
		write(fmt.Sprintf("bus/usb/devices/usb1/1-0:1.0/usb1-port%d/connect_type", i), "hotplug")
		write(fmt.Sprintf("bus/usb/devices/usb2/2-0:1.0/usb2-port%d/connect_type", i), "hotplug")
	}
	for _, p := range []int{7, 8, 9} {
		write(fmt.Sprintf("bus/usb/devices/usb1/1-0:1.0/usb1-port%d/connect_type", p), "hardwired")
	}
	write("bus/usb/devices/usb2/2-0:1.0/usb2-port7/connect_type", "not used")
	usb := func(path string, kv map[string]string) {
		for k, v := range kv {
			write("bus/usb/devices/"+path+"/"+k, v)
		}
	}
	usb("2-3", map[string]string{"speed": "5000", "manufacturer": "ACME", "product": "SSD", "idVendor": "1234", "idProduct": "ab12", "devnum": "2"})
	usb("1-5", map[string]string{"speed": "480", "manufacturer": "Logi", "product": "Receiver", "idVendor": "046d", "idProduct": "c52b", "devnum": "3"})
	usb("1-8", map[string]string{"speed": "12", "manufacturer": "CSCTEK", "product": "USB Audio and HID", "idVendor": "0573", "idProduct": "1573", "removable": "fixed", "devnum": "4"})

	c := IOCollector{root: root}
	h := c.Sample(ioTestSite, time.Now())
	if len(h.USB3Slots) != 6 || len(h.USB2Slots) != 0 {
		t.Fatalf("expected 6 physical USB 3 ports, got usb3=%v usb2=%v", h.USB3Slots, h.USB2Slots)
	}
	connected := map[string]bool{"USB 3.0 #3": true, "USB 3.0 #5": true}
	for i, s := range h.USB3Slots {
		wantLabel := fmt.Sprintf("USB 3.0 #%d", i+1)
		if s.PortLabel != wantLabel {
			t.Fatalf("slot %d label = %q, want %q", i, s.PortLabel, wantLabel)
		}
		wantState := "empty"
		if connected[s.PortLabel] {
			wantState = "connected"
		}
		if s.State != wantState {
			t.Fatalf("%s state = %q, want %q", s.PortLabel, s.State, wantState)
		}
	}
	byName := map[string]model.USBDevice{}
	for _, d := range h.USBDevices {
		byName[d.Name] = d
	}
	if d := byName["ACME SSD"]; d.PortLabel != "USB 3.0 #3" || d.RootPort != "3" {
		t.Fatalf("SS device mapped to %q port %q", d.PortLabel, d.RootPort)
	}
	if d := byName["Logi Receiver"]; d.PortLabel != "USB 3.0 #5" || d.RootPort != "5" {
		t.Fatalf("HS device on USB 3 connector mapped to %q port %q", d.PortLabel, d.RootPort)
	}
	if d := byName["CSCTEK USB Audio and HID"]; !d.Onboard || d.PortLabel != "" {
		t.Fatalf("onboard device must stay off front-panel slots: %+v", d)
	}
}

func BenchmarkHardwareIO(b *testing.B) {
	var c IOCollector
	for b.Loop() {
		c.ReadHardwareIO(ioTestSite)
	}
}

func BenchmarkActiveHardware(b *testing.B) {
	var c IOCollector
	fc := NewFanController("", FanGuardianHooks{})
	for b.Loop() {
		c.ReadHardwareIO(ioTestSite)
		fc.Read()
	}
}
