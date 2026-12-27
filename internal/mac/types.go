// Package mac reads how the Mac itself is doing: GPU, CPU, memory, power, heat.
//
// Nothing here needs admin rights. A reading that isn't available is nil, never
// zero, so the screen can leave it out instead of showing a wrong number.
package mac

// Sample is one reading of the machine.
type Sample struct {
	Chip     string `json:"chip,omitempty"`
	GPUCores int    `json:"gpu_cores,omitempty"`
	OS       string `json:"macos,omitempty"`

	GPUPercent *float64 `json:"gpu_percent,omitempty"` // share of the time the GPU was busy
	GPUMHz     *float64 `json:"gpu_mhz,omitempty"`     // average clock while busy
	CPUPercent *float64 `json:"cpu_percent,omitempty"` // all cores together, 0 to 100

	SystemWatts *float64 `json:"system_watts,omitempty"` // the whole Mac
	GPUWatts    *float64 `json:"gpu_watts,omitempty"`
	CPUWatts    *float64 `json:"cpu_watts,omitempty"`

	GPUTemp *float64 `json:"gpu_temp_c,omitempty"`
	CPUTemp *float64 `json:"cpu_temp_c,omitempty"`
	FanRPM  *float64 `json:"fan_rpm,omitempty"` // fastest fan
	Fans    int      `json:"fans,omitempty"`
	Thermal *int     `json:"thermal_level,omitempty"` // 0 normal, 1 moderate, 2 heavy, 3 and up critical

	MemTotal    int64    `json:"mem_total,omitempty"`
	MemUsed     *int64   `json:"mem_used,omitempty"`
	MemWired    *int64   `json:"mem_wired,omitempty"`
	MemPacked   *int64   `json:"mem_compressed,omitempty"`
	MemPressure *int     `json:"mem_pressure,omitempty"` // 1 normal, 2 warning, 4 critical
	SwapUsed    *int64   `json:"swap_used,omitempty"`
	SwapInRate  *float64 `json:"swap_in_bytes_per_s,omitempty"`

	// Source says how this was read: "sensors", "commands" or "sample data".
	Source string `json:"source"`
	// Missing lists what couldn't be read, for omlxtop doctor.
	Missing []string `json:"missing,omitempty"`
}

// ThermalName is macOS's own word for a thermal pressure level.
func ThermalName(level int) string {
	switch level {
	case 0:
		return "normal"
	case 1:
		return "moderate"
	case 2:
		return "heavy"
	case 3:
		return "trapping"
	}
	return "sleeping"
}

func ptr[T any](v T) *T { return &v }
