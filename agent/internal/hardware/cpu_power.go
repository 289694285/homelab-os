package hardware

import (
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Intel RAPL exposes package energy counters in microjoules. The delta between
// two samples divided by elapsed time gives the CPU package power in watts
// (CPU cores + uncore, not the whole-board input power).
const (
	raplPackageEnergyPath = "/sys/class/powercap/intel-rapl:0/energy_uj"
	raplMaxRangePath      = "/sys/class/powercap/intel-rapl:0/max_energy_range_uj"
)

type cpuPowerMeter struct {
	mu         sync.Mutex
	lastEnergy uint64
	lastAt     time.Time
	lastWatts  float64
	valid      bool
}

var raplPackageMeter cpuPowerMeter

func readUintFile(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func raplDeltaWatts(prev, cur uint64, dtSeconds float64) float64 {
	if dtSeconds <= 0 {
		return -1
	}
	var delta uint64
	if cur >= prev {
		delta = cur - prev
	} else {
		// Counter wrapped at max_energy_range_uj.
		maxRange, ok := readUintFile(raplMaxRangePath)
		if !ok || maxRange <= prev {
			return -1
		}
		delta = maxRange - prev + cur
	}
	watts := float64(delta) / 1e6 / dtSeconds
	if math.IsNaN(watts) || math.IsInf(watts, 0) || watts < 0 || watts > 500 {
		return -1
	}
	return math.Round(watts*10) / 10
}

// ReadW returns the current CPU package power in watts from RAPL. It keeps a
// rolling baseline so the regular 2s telemetry loop reports the average over
// the last interval without blocking. When there is no usable baseline yet
// (first call or after a long gap) it takes a short 250ms sample instead.
func (m *cpuPowerMeter) ReadW() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()

	energy, ok := readUintFile(raplPackageEnergyPath)
	if !ok {
		return 0
	}
	now := time.Now()
	if m.valid {
		dt := now.Sub(m.lastAt).Seconds()
		if dt < 0.2 {
			return m.lastWatts
		}
		if dt <= 30 {
			if w := raplDeltaWatts(m.lastEnergy, energy, dt); w >= 0 {
				m.lastEnergy, m.lastAt, m.lastWatts = energy, now, w
				return w
			}
		}
	}

	e1, t1 := energy, now
	time.Sleep(250 * time.Millisecond)
	e2, ok := readUintFile(raplPackageEnergyPath)
	if !ok {
		return m.lastWatts
	}
	t2 := time.Now()
	w := raplDeltaWatts(e1, e2, t2.Sub(t1).Seconds())
	if w < 0 {
		w = m.lastWatts
	}
	m.lastEnergy, m.lastAt, m.lastWatts, m.valid = e2, t2, w, true
	return w
}

// CPUPowerW returns the latest CPU package power estimate in watts, or 0 when
// the platform does not expose an Intel RAPL energy counter.
func CPUPowerW() float64 {
	return raplPackageMeter.ReadW()
}
