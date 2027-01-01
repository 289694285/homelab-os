package hardware

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
)

type diskSample struct {
	at          time.Time
	read, write uint64
}

// IOCollector gathers USB, display, serial console, bridge FDB, and disk I/O
// telemetry from Linux sysfs. Callers must serialize calls and never mutate
// a previously published snapshot.
type IOCollector struct {
	root    string
	disks   map[string]diskSample
	devices map[string]model.USBDevice
	slots   map[string]string
}

func (c *IOCollector) diskRates(name, key string, now time.Time, next map[string]diskSample) (*float64, *float64) {
	fields := strings.Fields(ReadAttr(c.root + "/block/" + name + "/stat"))
	if len(fields) < 7 {
		return nil, nil
	}
	r, e := strconv.ParseUint(fields[2], 10, 64)
	w, f := strconv.ParseUint(fields[6], 10, 64)
	if e != nil || f != nil {
		return nil, nil
	}
	prev, ok := c.disks[key]
	next[key] = diskSample{now, r, w}
	dt := now.Sub(prev.at).Seconds()
	if !ok || dt > 6 || r < prev.read || w < prev.write {
		return nil, nil
	}
	if dt < 0.2 {
		next[key] = prev
		return nil, nil
	}
	scale := 512.0 / 1e6 / dt
	rd, wr := float64(r-prev.read)*scale, float64(w-prev.write)*scale
	return &rd, &wr
}

func virtualBus(parent string) bool {
	product := strings.ToLower(ReadAttr(parent + "/product"))
	driver, _ := os.Readlink(parent + "/driver")
	path, _ := os.Readlink(parent)
	return strings.Contains(product, "virtual") || strings.Contains(product, "vhci") || strings.Contains(driver, "vhci_hcd") || strings.Contains(path, "vhci_hcd")
}

func describeUSB(path string, bus int, devPath string) model.USBDevice {
	get := func(field string) string { return ReadAttr(path + "/" + field) }
	d := model.USBDevice{
		Bus:         bus,
		DevPath:     devPath,
		Name:        strings.TrimSpace(get("manufacturer") + " " + get("product")),
		VendorID:    get("idVendor"),
		ProductID:   get("idProduct"),
		DeviceClass: "other",
	}
	d.SpeedMbps, _ = strconv.ParseFloat(get("speed"), 64)
	if ma, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(get("bMaxPower"), "mA"))); err == nil {
		d.MaxPowerMa = &ma
	}
	classes := " " + get("bDeviceClass") + " "
	var drivers string
	interfaces, _ := filepath.Glob(path + "/*:*")
	for _, iface := range interfaces {
		classes += ReadAttr(iface+"/bInterfaceClass") + " "
		link, _ := os.Readlink(iface + "/driver")
		drivers += " " + filepath.Base(link)
	}
	classes = strings.ToLower(classes)
	blocks, _ := filepath.Glob(path + "/*/host*/target*/*/block/*")
	switch {
	case len(blocks) > 0 || strings.Contains(classes, " 08 "):
		d.DeviceClass = "storage"
		if len(blocks) > 0 {
			d.BlockDevice = filepath.Base(blocks[0])
		}
	case strings.Contains(drivers, "option") || strings.Contains(drivers, "qmi_wwan") || strings.Contains(drivers, "cdc_mbim") || strings.Contains(drivers, "sierra"):
		d.DeviceClass = "modem"
	case strings.Contains(drivers, "cdc_acm") || strings.Contains(drivers, "serial") || strings.Contains(drivers, "ftdi") || strings.Contains(drivers, "cp210") || strings.Contains(drivers, "ch341") || strings.Contains(drivers, "pl2303"):
		d.DeviceClass = "serial"
	case strings.Contains(classes, " 02 ") || strings.Contains(classes, " 0a ") || strings.Contains(classes, " e0 ") || strings.Contains(drivers, "r815") || strings.Contains(drivers, "asix"):
		d.DeviceClass = "network"
	case strings.Contains(classes, " 03 "):
		d.DeviceClass = "hid"
	}
	return d
}

type usbConnector struct {
	port  int
	hasSS bool
	label string
	paths []string
}

// detectUSBConnectors maps the controller's external root ports. A physical
// USB 3 connector exposes both a USB 2 lane and a USB 3 lane; Linux numbers the
// paired root ports the same on both root hubs, so they merge into one slot.
// Hotplug ports are external connectors; hardwired ports stay internal (board
// devices or unpopulated headers).
func detectUSBConnectors(root string) ([]usbConnector, map[string]string) {
	base := root + "/bus/usb/devices"
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, nil
	}
	byPort := map[int]*usbConnector{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "usb") {
			continue
		}
		idx, err := strconv.Atoi(strings.TrimPrefix(name, "usb"))
		if err != nil || idx <= 0 {
			continue
		}
		hub := base + "/" + name
		bus, ok := ReadSysfsInt(hub + "/busnum")
		if !ok || bus <= 0 {
			continue
		}
		speed, _ := strconv.ParseFloat(strings.TrimSpace(ReadAttr(hub+"/speed")), 64)
		ss := speed >= 5000
		portsDir := hub + "/" + strconv.Itoa(bus) + "-0:1.0"
		ports, err := os.ReadDir(portsDir)
		if err != nil {
			continue
		}
		prefix := name + "-port"
		for _, p := range ports {
			pname := p.Name()
			if !strings.HasPrefix(pname, prefix) {
				continue
			}
			port, err := strconv.Atoi(strings.TrimPrefix(pname, prefix))
			if err != nil || port <= 0 {
				continue
			}
			if ReadAttr(portsDir+"/"+pname+"/connect_type") != "hotplug" {
				continue
			}
			c := byPort[port]
			if c == nil {
				c = &usbConnector{port: port}
				byPort[port] = c
			}
			if ss {
				c.hasSS = true
			}
			c.paths = append(c.paths, strconv.Itoa(bus)+"-"+strconv.Itoa(port))
		}
	}
	if len(byPort) == 0 {
		return nil, nil
	}
	ports := make([]int, 0, len(byPort))
	for port := range byPort {
		ports = append(ports, port)
	}
	slices.Sort(ports)
	connectors := make([]usbConnector, 0, len(ports))
	lanes := map[string]string{}
	n2, n3 := 0, 0
	for _, port := range ports {
		c := *byPort[port]
		if c.hasSS {
			n3++
			c.label = "USB 3.0 #" + strconv.Itoa(n3)
		} else {
			n2++
			c.label = "USB 2.0 #" + strconv.Itoa(n2)
		}
		for _, path := range c.paths {
			lanes[path] = c.label
		}
		connectors = append(connectors, c)
	}
	return connectors, lanes
}

func (c *IOCollector) usb(out *model.HardwareIOTelemetry, now time.Time, next map[string]diskSample) {
	base := c.root + "/bus/usb/devices/"
	entries, err := os.ReadDir(base)
	state := "empty"
	if err != nil {
		state = "unknown"
	}
	connectors, lanes := detectUSBConnectors(c.root)
	dynamic := len(connectors) > 0
	if dynamic {
		out.USB2Slots = []model.USBSlot{}
		out.USB3Slots = []model.USBSlot{}
		for _, conn := range connectors {
			slot := model.USBSlot{PortLabel: conn.label, State: state}
			if conn.hasSS {
				out.USB3Slots = append(out.USB3Slots, slot)
			} else {
				out.USB2Slots = append(out.USB2Slots, slot)
			}
		}
	} else {
		out.USB2Slots = make([]model.USBSlot, 2)
		out.USB3Slots = make([]model.USBSlot, 2)
		for i := range out.USB2Slots {
			n := strconv.Itoa(i + 1)
			out.USB2Slots[i] = model.USBSlot{PortLabel: "USB 2.0 #" + n, State: state}
			out.USB3Slots[i] = model.USBSlot{PortLabel: "USB 3.0 #" + n, State: state}
		}
	}
	devices := make(map[string]model.USBDevice)
	// Reuse descriptors only while the kernel's device number is unchanged.
	// A storage interface may appear before its SCSI disk is ready.
	type attached struct {
		device  model.USBDevice
		name    string
		root    string
		onboard bool
	}
	var all []attached
	for _, entry := range entries {
		name := entry.Name()
		b, p, ok := strings.Cut(name, "-")
		if !ok || strings.Contains(name, ":") || p == "" {
			continue
		}
		bus, err := strconv.Atoi(b)
		if err != nil || bus < 1 {
			continue
		}
		path := base + name
		key := name + ":" + ReadAttr(path+"/devnum")
		d, known := c.devices[key]
		if !known || d.SpeedMbps <= 0 || d.DeviceClass == "other" || d.DeviceClass == "storage" && d.BlockDevice == "" {
			if virtualBus(base + "usb" + b) {
				continue
			}
			d = describeUSB(path, bus, p)
		}
		if d.VendorID == "" && d.ProductID == "" && d.SpeedMbps == 0 {
			continue
		}
		// Firmware marks soldered/internal USB devices as non-removable.
		// They stay visible, but never occupy a front-panel USB slot.
		d.RootPort = p
		d.Onboard = strings.EqualFold(strings.TrimSpace(ReadAttr(path+"/removable")), "fixed")
		devices[key] = d
		if d.BlockDevice != "" {
			d.ReadMBs, d.WriteMBs = c.diskRates(d.BlockDevice, key+"/"+d.BlockDevice, now, next)
		}
		if d.Onboard {
			d.PortLabel = ""
			all = append(all, attached{d, name, name, true})
			continue
		}
		// A downstream hub shares one physical connector with all its children.
		root, _, _ := strings.Cut(name, ".")
		all = append(all, attached{d, name, root, false})
	}
	slots := map[string]string{}
	for _, item := range all {
		d := item.device
		if item.onboard {
			out.USBDevices = append(out.USBDevices, d)
			continue
		}
		if dynamic {
			if label := lanes[item.root]; label != "" {
				slots[item.root] = label
				d.PortLabel = label
			}
		} else if slots[item.root] == "" && d.SpeedMbps > 0 {
			group := out.USB2Slots
			if d.SpeedMbps >= 5000 {
				group = out.USB3Slots
			}
			for _, slot := range group {
				taken := false
				for _, label := range slots {
					if slot.PortLabel == label {
						taken = true
						break
					}
				}
				if !taken {
					slots[item.root] = slot.PortLabel
					d.PortLabel = slot.PortLabel
					break
				}
			}
		} else if label := slots[item.root]; label != "" {
			d.PortLabel = label
		}
		for i := range out.USB2Slots {
			if out.USB2Slots[i].PortLabel == d.PortLabel {
				out.USB2Slots[i].State = "connected"
			}
		}
		for i := range out.USB3Slots {
			if out.USB3Slots[i].PortLabel == d.PortLabel {
				out.USB3Slots[i].State = "connected"
			}
		}
		out.USBDevices = append(out.USBDevices, d)
	}
	c.devices, c.slots = devices, slots
}

// Linux bridge FDB records are 16 bytes. Only learned, non-local MACs
// provide evidence of which physical port a client is behind.
func bridgeClients(root string) map[string]string {
	data, err := os.ReadFile(root + "/class/net/br-lan/brforward")
	if err != nil || len(data) < 16 {
		return nil
	}
	ports := map[int]string{}
	for i := 1; i <= 5; i++ {
		name := "eth" + strconv.Itoa(i)
		if n, err := strconv.ParseInt(ReadAttr(root+"/class/net/"+name+"/brport/port_no"), 0, 32); err == nil {
			ports[int(n)] = strings.ToUpper(name)
		}
	}
	result := map[string]string{}
	for ; len(data) >= 16; data = data[16:] {
		port := ports[int(data[6])|int(data[12])<<8]
		if data[7] == 0 && port != "" {
			result[net.HardwareAddr(data[:6]).String()] = port
		}
	}
	return result
}

// ReadHardwareIO samples sysfs hardware I/O telemetry using the current wall clock.
func (c *IOCollector) ReadHardwareIO(site *config.SiteConfig) *model.HardwareIOTelemetry {
	if c.root == "" {
		c.root = "/sys"
	}
	return c.Sample(site, time.Now())
}

// Sample reads hardware I/O state at the provided timestamp.
func (c *IOCollector) Sample(site *config.SiteConfig, now time.Time) *model.HardwareIOTelemetry {
	status := func(conn string) string {
		v := ReadAttr(c.root + "/class/drm/card0-" + conn + "/status")
		if v == "connected" || v == "disconnected" {
			return v
		}
		return "unknown"
	}
	out := &model.HardwareIOTelemetry{
		HDMI:       status("HDMI-A-1"),
		DP:         status("DP-1"),
		Console:    "unknown",
		USBDevices: []model.USBDevice{},
		LANPorts:   bridgeClients(c.root),
	}
	if n, ok := ReadSysfsInt(c.root + "/class/tty/ttyS0/type"); ok && n > 0 {
		out.Console = "ttyS0"
		if s := ReadAttr(c.root + "/class/tty/ttyS0/console"); s == "Y" || s == "N" {
			active := s == "Y"
			out.ConsoleActive = &active
		}
	}
	next := make(map[string]diskSample)
	c.usb(out, now, next)
	// These are the gateway's internal disks. Never count USB as SATA if
	// Linux assigns sda to a removable disk after a reboot.
	var total float64
	valid := true
	primary, secondary := TrackedBlockDevices(site)
	names := slices.DeleteFunc([]string{primary, secondary}, func(name string) bool { return name == "" })
	valid = valid && len(names) > 0
	for _, name := range slices.Compact(names) {
		if path, _ := os.Readlink(c.root + "/block/" + name); strings.Contains(path, "/usb") {
			valid = false
			break
		}
		r, w := c.diskRates(name, name, now, next)
		if r == nil {
			valid = false
			continue
		}
		total += *r + *w
	}
	if valid {
		out.DiskActiveMBs = &total
	}
	c.disks = next
	return out
}
