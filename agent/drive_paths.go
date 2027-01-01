package main

import (
	"os"
	"strings"
	"sync"

	"homelab-agent/internal/config"
	"homelab-agent/internal/drive"
	hw "homelab-agent/internal/hardware"
)

type driveFileRoot struct {
	requireMount bool
	system       bool
	dataDir      string
	ID           string  `json:"id"`
	Label        string  `json:"label"`
	Subtitle     string  `json:"subtitle"`
	MountPoint   string  `json:"mountPoint"`
	Filesystem   string  `json:"filesystem"`
	Exists       bool    `json:"exists"`
	TotalGb      float64 `json:"totalGb"`
	UsedGb       float64 `json:"usedGb"`
	FreeGb       float64 `json:"freeGb"`
}

func toDriveRoot(r driveFileRoot) drive.Root {
	return drive.Root{
		RequireMount: r.requireMount,
		System:       r.system,
		DataDir:      r.dataDir,
		ID:           r.ID,
		Label:        r.Label,
		Subtitle:     r.Subtitle,
		MountPoint:   r.MountPoint,
		Filesystem:   r.Filesystem,
		Exists:       r.Exists,
		TotalGb:      r.TotalGb,
		UsedGb:       r.UsedGb,
		FreeGb:       r.FreeGb,
	}
}

func fromDriveRoot(r drive.Root) driveFileRoot {
	return driveFileRoot{
		requireMount: r.RequireMount,
		system:       r.System,
		dataDir:      r.DataDir,
		ID:           r.ID,
		Label:        r.Label,
		Subtitle:     r.Subtitle,
		MountPoint:   r.MountPoint,
		Filesystem:   r.Filesystem,
		Exists:       r.Exists,
		TotalGb:      r.TotalGb,
		UsedGb:       r.UsedGb,
		FreeGb:       r.FreeGb,
	}
}

func toDriveRoots(roots []driveFileRoot) []drive.Root {
	out := make([]drive.Root, len(roots))
	for i, r := range roots {
		out[i] = toDriveRoot(r)
	}
	return out
}

func fromDriveRoots(roots []drive.Root) []driveFileRoot {
	out := make([]driveFileRoot, len(roots))
	for i, r := range roots {
		out[i] = fromDriveRoot(r)
	}
	return out
}

var allowedDriveRoots = fromDriveRoots(drive.DefaultRoots())

func driveRootsFromSite(site *config.SiteConfig) []driveFileRoot {
	if site == nil || len(site.DriveRoots) == 0 {
		return allowedDriveRoots
	}
	return fromDriveRoots(drive.RootsFromSite(site))
}

// dynamicDriveRoots returns the configured file roots plus any mounted USB
// partitions, so a hot-plugged drive is browsable without config changes.
func dynamicDriveRoots() []drive.Root {
	return append(toDriveRoots(allowedDriveRoots), usbDriveRoots()...)
}

// usbDriveRoots discovers mounted partitions of USB-attached disks.
func usbDriveRoots() []drive.Root {
	b, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return nil
	}
	rep := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\")
	var out []drive.Root
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		dev := rep.Replace(f[0])
		if !strings.HasPrefix(dev, "/dev/sd") {
			continue
		}
		base := strings.TrimPrefix(dev, "/dev/")
		digits := strings.TrimRight(base, "0123456789")
		if digits == "" || digits == base || hw.DetectDiskTransport(digits) != "USB" {
			continue
		}
		out = append(out, drive.Root{
			ID:           "usb-" + base,
			Label:        "USB",
			Subtitle:     base,
			MountPoint:   rep.Replace(f[1]),
			Filesystem:   f[2],
			RequireMount: true,
		})
	}
	return out
}

func buildDriveFileRoots() []driveFileRoot {
	return fromDriveRoots(drive.BuildFileRoots(dynamicDriveRoots()))
}

func isSubpath(base, target string) bool {
	return drive.IsSubpath(base, target)
}

func resolveSafeDrivePath(rootID, rawRel string) (driveFileRoot, string, string, string, int, string) {
	root, base, target, clean, status, msg := drive.ResolveSafeDrivePath(dynamicDriveRoots(), rootID, rawRel)
	return fromDriveRoot(root), base, target, clean, status, msg
}

func classifyPreviewKind(ext string) string {
	return drive.ClassifyPreviewKind(ext)
}

func safeInlineMime(ext string) string {
	return drive.SafeInlineMime(ext)
}

var driveFilesMu sync.Mutex

func isValidFileName(name string) bool {
	return drive.IsValidFileName(name)
}
