package mac

import (
	"context"
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestLayouts(t *testing.T) {
	var k smcKeyData
	if unsafe.Sizeof(k) != 80 || unsafe.Offsetof(k.Size) != 28 || unsafe.Offsetof(k.Result) != 40 ||
		unsafe.Offsetof(k.Command) != 42 || unsafe.Offsetof(k.Index) != 44 || unsafe.Offsetof(k.Bytes) != 48 {
		t.Error("the SMC record has the wrong shape")
	}
	var v vmStat64
	if unsafe.Sizeof(v) != 152 || unsafe.Offsetof(v.SwapIns) != 112 || unsafe.Offsetof(v.Compressor) != 128 {
		t.Error("the memory record has the wrong shape")
	}
}

func TestBusy(t *testing.T) {
	mhz := []float64{400, 800, 1200}
	cases := []struct {
		name    string
		states  []state
		percent float64 // -1 for no reading
		clock   float64
	}{
		{"half busy", []state{{"OFF", 50}, {"P1", 25}, {"P2", 0}, {"P3", 25}}, 50, 800},
		{"idle", []state{{"OFF", 100}, {"P1", 0}, {"P2", 0}, {"P3", 0}}, 0, -1},
		{"two kinds of rest", []state{{"DOWN", 25}, {"IDLE", 25}, {"P1", 50}, {"P2", 0}, {"P3", 0}}, 50, 400},
		{"unused extra state", []state{{"OFF", 0}, {"P1", 1}, {"P2", 0}, {"P3", 0}, {"P4", 0}}, 100, 400},
		{"state without a known clock", []state{{"OFF", 0}, {"P1", 1}, {"P2", 0}, {"P3", 0}, {"P4", 9}}, 100, -1},
		{"no time passed", []state{{"OFF", 0}, {"P1", 0}}, -1, -1},
		{"counter went back", []state{{"OFF", -5}, {"P1", 10}}, -1, -1},
		{"nothing", nil, -1, -1},
	}
	is := func(p *float64, want float64) bool {
		if want < 0 {
			return p == nil
		}
		return p != nil && math.Abs(*p-want) < 0.01
	}
	for _, c := range cases {
		p, f := busy(c.states, mhz)
		if !is(p, c.percent) || !is(f, c.clock) {
			t.Errorf("%s: got %v and %v", c.name, p, f)
		}
	}
}

func TestWatts(t *testing.T) {
	if w, ok := watts(5000, "mJ", 500*time.Millisecond); !ok || w != 10 {
		t.Errorf("mJ: %v %v", w, ok)
	}
	if w, ok := watts(2e9, "nJ ", time.Second); !ok || w != 2 {
		t.Errorf("nJ: %v %v", w, ok)
	}
	for _, bad := range []struct {
		d int64
		u string
		t time.Duration
	}{{1, "J?", time.Second}, {-1, "mJ", time.Second}, {1, "mJ", 0}} {
		if _, ok := watts(bad.d, bad.u, bad.t); ok {
			t.Errorf("%+v gave a reading", bad)
		}
	}
}

func TestClockTable(t *testing.T) {
	pack := func(v ...uint32) []byte {
		b := make([]byte, 4*len(v))
		for i, x := range v {
			binary.LittleEndian.PutUint32(b[4*i:], x)
		}
		return b
	}
	if got := clockTable(pack(0, 0, 338e6, 1, 1380e6, 2)); len(got) != 2 || got[0] != 338 || got[1] != 1380 {
		t.Errorf("Hz table = %v", got)
	}
	if got := clockTable(pack(338000, 1)); got != nil {
		t.Errorf("a table in another unit gave %v, want no reading", got)
	}
}

func TestTemperaturesLeaveOutSleepingSensors(t *testing.T) {
	if got := averageTemp([]float64{60, 70, 2, -5, 400}); got == nil || *got != 65 {
		t.Errorf("got %v", got)
	}
	if averageTemp([]float64{1}) != nil {
		t.Error("only a sleeping sensor should give no reading")
	}
}

func TestCheckPower(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	if checkPower(f(30), f(40)) == nil || checkPower(f(30), nil) == nil {
		t.Error("a fair reading was dropped")
	}
	if checkPower(f(400), f(40)) != nil || checkPower(f(900), nil) != nil {
		t.Error("an impossible reading was kept")
	}
}

const vmStatText = `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                               53241.
Pages active:                           1000000.
Pages inactive:                          900000.
Pages speculative:                        10000.
Pages throttled:                              0.
Pages wired down:                        500000.
Pages purgeable:                          10000.
"Translation faults":                 987654321.
File-backed pages:                       600000.
Anonymous pages:                        1310000.
Pages occupied by compressor:            200000.
Swapins:                                     42.
`

func TestCommands(t *testing.T) {
	fake := func(_ context.Context, name string, _ ...string) string {
		switch {
		case strings.HasSuffix(name, "ioreg"):
			return `  "gpu-core-count" = 40
  "PerformanceStatistics" = {"In use system memory"=123,"Device Utilization %"=87,"Tiler Utilization %"=3}`
		case strings.HasSuffix(name, "vm_stat"):
			return vmStatText
		}
		return "51539607552\n1\ntotal = 2048.00M  used = 512.50M  free = 1535.50M  (encrypted)\nApple M3 Max\n"
	}
	s := byCommands(context.Background(), fake)
	if *s.GPUPercent != 87 || s.GPUCores != 40 || *s.MemUsed != 2000000*16384 || *s.SwapUsed != 537395200 ||
		s.MemTotal != 48<<30 || *s.MemPressure != 1 || s.Chip != "Apple M3 Max" {
		t.Errorf("got %+v", s)
	}
	empty := byCommands(context.Background(), func(context.Context, string, ...string) string { return "" })
	if empty.GPUPercent != nil || empty.MemUsed != nil || empty.SwapUsed != nil {
		t.Errorf("no output should give no readings, got %+v", empty)
	}
}
