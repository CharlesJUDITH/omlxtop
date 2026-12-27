package mac

import (
	"encoding/binary"
	"math"
	"strings"
	"time"
)

// smcKeyData is the record the System Management Controller reads and writes.
// The layout is fixed by the driver: 80 bytes.
type smcKeyData struct {
	Key     uint32
	Vers    [6]byte
	_       [2]byte
	PLimit  [16]byte
	Size    uint32
	Type    uint32
	Attr    uint8
	_       [3]byte
	Result  uint8
	Status  uint8
	Command uint8
	_       uint8
	Index   uint32
	Bytes   [32]byte
}

const (
	smcReadValue = 5
	smcReadIndex = 8
	smcReadInfo  = 9
)

func fourCC(s string) uint32 {
	if len(s) != 4 {
		return 0
	}
	return binary.BigEndian.Uint32([]byte(s))
}

func fourCCName(v uint32) string {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return string(b[:])
}

var typeFloat = fourCC("flt ")

func smcFloat(d smcKeyData) (float64, bool) {
	if d.Type != typeFloat || d.Size != 4 {
		return 0, false
	}
	v := float64(math.Float32frombits(binary.LittleEndian.Uint32(d.Bytes[:4])))
	return v, !math.IsNaN(v) && !math.IsInf(v, 0)
}

// Which SMC keys are which isn't documented by Apple. These prefixes are what
// open source monitors have settled on for Apple silicon.
func isGPUTempKey(k string) bool { return strings.HasPrefix(k, "Tg") }
func isCPUTempKey(k string) bool {
	return strings.HasPrefix(k, "Tp") || strings.HasPrefix(k, "Te") ||
		strings.HasPrefix(k, "Ts") && !strings.HasSuffix(k, "P")
}
func isFanKey(k string) bool {
	return len(k) == 4 && k[0] == 'F' && k[1] >= '0' && k[1] <= '9' && k[2:] == "Ac"
}

// averageTemp leaves out sensors that are asleep, which read a few degrees.
func averageTemp(vals []float64) *float64 {
	sum, n := 0.0, 0
	for _, v := range vals {
		if v > 10 && v < 150 {
			sum += v
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return ptr(sum / float64(n))
}

type state struct {
	name string
	time int64
}

// busy turns the time a part spent in each state into the share of time it was
// busy, and its average clock while busy when the clock table fits the states.
func busy(states []state, mhz []float64) (percent *float64, clock *float64) {
	var total, active int64
	var on []int64
	for _, s := range states {
		if s.time < 0 {
			return nil, nil
		}
		total += s.time
		switch s.name {
		case "OFF", "IDLE", "DOWN":
		default:
			on = append(on, s.time)
			active += s.time
		}
	}
	if total == 0 || len(on) == 0 {
		return nil, nil
	}
	percent = ptr(100 * float64(active) / float64(total))
	if active > 0 && len(mhz) > 0 && len(on) >= len(mhz) {
		sum := 0.0
		for i, f := range mhz {
			sum += f * float64(on[i])
		}
		// States past the table never run on chips seen so far; if one did, the
		// average would be wrong, so say nothing.
		for _, t := range on[len(mhz):] {
			if t > 0 {
				return percent, nil
			}
		}
		clock = ptr(sum / float64(active))
	}
	return percent, clock
}

// watts turns an energy counter's step into power.
func watts(delta int64, unit string, took time.Duration) (float64, bool) {
	per := map[string]float64{"mJ": 1e3, "uJ": 1e6, "nJ": 1e9}[strings.TrimSpace(unit)]
	if per == 0 || took <= 0 || delta < 0 {
		return 0, false
	}
	return float64(delta) / per / took.Seconds(), true
}

// clockTable reads the clocks out of a "voltage-states" table: pairs of 32-bit
// clock and voltage. Zero clocks are padding.
func clockTable(raw []byte) []float64 {
	var out []float64
	for i := 0; i+8 <= len(raw); i += 8 {
		if hz := binary.LittleEndian.Uint32(raw[i:]); hz > 0 {
			out = append(out, float64(hz)/1e6)
		}
	}
	// A GPU clock lies between 100 MHz and 5 GHz. Anything else means the table
	// is in a unit we don't know.
	for _, f := range out {
		if f < 100 || f > 5000 {
			return nil
		}
	}
	return out
}

// vmStat64 mirrors struct vm_statistics64 from <mach/vm_statistics.h>.
type vmStat64 struct {
	Free, Active, Inactive, Wired                                 uint32
	ZeroFill, Reactivations, PageIns, PageOuts, Faults, CowFaults uint64
	Lookups, Hits, Purges                                         uint64
	Purgeable, Speculative                                        uint32
	Decompressions, Compressions, SwapIns, SwapOuts               uint64
	Compressor, Throttled, External, Internal                     uint32
	Uncompressed                                                  uint64
}

// used is Activity Monitor's "Memory Used" in pages: everything that isn't free
// or a cached file.
func (v vmStat64) used() int64 {
	u := int64(v.Active) + int64(v.Inactive) + int64(v.Speculative) + int64(v.Wired) +
		int64(v.Compressor) - int64(v.Purgeable) - int64(v.External)
	return max(u, 0)
}

// checkPower drops readings that can't be true: a part drawing more than the
// whole Mac by a wide margin. macOS 27 can hold a counter still and then catch
// up in one step.
func checkPower(part, system *float64) *float64 {
	if part == nil {
		return nil
	}
	if *part > 500 || system != nil && *system > 0 && *part > 2**system+20 {
		return nil
	}
	return part
}
