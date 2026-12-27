//go:build applestub

package mac

import (
	"bufio"
	"encoding/json"
	"io"
	"math"
	"testing"
	"time"

	"github.com/ebitengine/purego"
)

// Run with scripts/test-sensors.sh.

func near(t *testing.T, what string, got *float64, want, slack float64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s: no reading", what)
	} else if math.Abs(*got-want) > slack {
		t.Errorf("%s = %.3f, want %.3f", what, *got, want)
	}
}

func TestSensorsAgainstStub(t *testing.T) {
	s, err := openSensors()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.missing) > 0 {
		t.Fatalf("missing: %v", s.missing)
	}
	s.read()
	time.Sleep(200 * time.Millisecond)
	got := s.read()
	near(t, "GPU busy", got.GPUPercent, 90, 0.01)
	near(t, "GPU clock", got.GPUMHz, (338*100+618*300+1380*500)/900.0, 0.01)
	near(t, "GPU watts", got.GPUWatts, 28, 0.5)
	near(t, "CPU watts", got.CPUWatts, 4, 0.2)
	near(t, "whole Mac watts", got.SystemWatts, 41.5, 0.001)
	near(t, "GPU temperature", got.GPUTemp, 62, 0.001)
	near(t, "CPU temperature", got.CPUTemp, 51, 0.001)
	near(t, "fan", got.FanRPM, 2300, 0.001)
	near(t, "CPU busy, with a counter that wraps", got.CPUPercent, 25, 0.001)
	if got.SwapInRate == nil || *got.SwapInRate < 30e6 || *got.SwapInRate > 90e6 {
		t.Errorf("swap rate = %v, want about 82 MB/s", got.SwapInRate)
	}
	if got.Chip != "Apple M3 Max" || got.OS != "26.2" || got.GPUCores != 40 || got.MemTotal != 48<<30 {
		t.Errorf("machine = %+v", got)
	}
	if *got.MemUsed != 2000000*16384 || *got.MemPressure != 2 || *got.SwapUsed != 1<<30 || *got.Thermal != 1 {
		t.Errorf("memory = %d, pressure %d, swap %d, thermal %d", *got.MemUsed, *got.MemPressure, *got.SwapUsed, *got.Thermal)
	}
	near(t, "driver's own GPU figure", deviceBusy(), 88, 0.001)
}

func TestSensorsDoNotLeak(t *testing.T) {
	s, err := openSensors()
	if err != nil {
		t.Fatal(err)
	}
	lib, _ := purego.Dlopen(libSystem, purego.RTLD_LAZY)
	var live func() int32
	purego.RegisterLibFunc(&live, lib, "applestub_live")
	s.read()
	deviceBusy()
	before := live()
	for range 20 {
		time.Sleep(55 * time.Millisecond)
		s.read()
		deviceBusy()
	}
	if after := live(); after != before {
		t.Errorf("macOS objects grew from %d to %d", before, after)
	}
}

func TestHelperStopsWhenItsParentGoes(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- Helper(inR, outW, 60*time.Millisecond) }()
	line, err := bufio.NewReader(outR).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var s Sample
	if err := json.Unmarshal(line, &s); err != nil || s.Source != "sensors" {
		t.Fatalf("first line %q: %v", line, err)
	}
	inW.Close()
	go func() { _, _ = io.Copy(io.Discard, outR) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the helper kept running")
	}
}
