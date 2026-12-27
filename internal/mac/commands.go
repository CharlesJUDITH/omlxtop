package mac

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// When the sensor process can't run, these commands that come with macOS still
// give the GPU load and memory. Power, clocks and heat are then missing.

type runner func(ctx context.Context, name string, args ...string) string

func run(ctx context.Context, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

var (
	reDeviceBusy = regexp.MustCompile(`"Device Utilization %"\s*=\s*(\d+)`)
	reGPUCores   = regexp.MustCompile(`"gpu-core-count"\s*=\s*(\d+)`)
	rePageSize   = regexp.MustCompile(`page size of (\d+) bytes`)
	reVMLine     = regexp.MustCompile(`(?m)^"?([^":]+)"?:\s+(\d+)\.?\s*$`)
	reSwapUsed   = regexp.MustCompile(`used = ([\d.]+)([KMGT])`)
)

func byCommands(ctx context.Context, run runner) Sample {
	s := Sample{Source: "commands", Missing: []string{"clocks, power, temperatures and fans"}}
	gpu := run(ctx, "/usr/sbin/ioreg", "-r", "-d", "1", "-w", "0", "-c", "AGXAccelerator")
	if m := reDeviceBusy.FindStringSubmatch(gpu); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && v <= 100 {
			s.GPUPercent = &v
		}
	}
	if m := reGPUCores.FindStringSubmatch(gpu); m != nil {
		s.GPUCores, _ = strconv.Atoi(m[1])
	}
	parseVMStat(run(ctx, "/usr/bin/vm_stat"), &s)
	lines := strings.Split(strings.TrimSpace(run(ctx, "/usr/sbin/sysctl", "-n",
		"hw.memsize", "kern.memorystatus_vm_pressure_level", "vm.swapusage", "machdep.cpu.brand_string")), "\n")
	if len(lines) == 4 {
		s.MemTotal, _ = strconv.ParseInt(lines[0], 10, 64)
		if v, err := strconv.Atoi(lines[1]); err == nil {
			s.MemPressure = &v
		}
		if m := reSwapUsed.FindStringSubmatch(lines[2]); m != nil {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				unit := map[string]float64{"K": 1 << 10, "M": 1 << 20, "G": 1 << 30, "T": 1 << 40}[m[2]]
				s.SwapUsed = ptr(int64(v * unit))
			}
		}
		s.Chip = lines[3]
	}
	return s
}

func parseVMStat(text string, s *Sample) {
	m := rePageSize.FindStringSubmatch(text)
	if m == nil {
		return
	}
	page, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return
	}
	v := map[string]int64{}
	for _, l := range reVMLine.FindAllStringSubmatch(text, -1) {
		n, err := strconv.ParseInt(l[2], 10, 64)
		if err == nil {
			v[strings.ToLower(l[1])] = n
		}
	}
	if _, ok := v["pages active"]; !ok {
		return
	}
	used := v["pages active"] + v["pages inactive"] + v["pages speculative"] + v["pages wired down"] +
		v["pages occupied by compressor"] - v["pages purgeable"] - v["file-backed pages"]
	s.MemUsed = ptr(max(used, 0) * page)
	s.MemWired = ptr(v["pages wired down"] * page)
	s.MemPacked = ptr(v["pages occupied by compressor"] * page)
}
