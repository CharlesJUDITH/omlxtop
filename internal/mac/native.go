//go:build darwin || applestub

package mac

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The functions below live in macOS's own libraries. They are looked up when the
// program starts, so it builds without Xcode and from any computer. IOReport and
// the SMC have no public documentation. How they are called here follows what the
// open source monitors macmon and mactop found out; see the README.
var (
	cfRelease               func(uintptr)
	cfStringCreate          func(alloc uintptr, s string, enc uint32) uintptr
	cfStringGetCString      func(s uintptr, buf *byte, size int, enc uint32) bool
	cfDictionaryGetValue    func(d, k uintptr) uintptr
	cfDictionaryGetCount    func(d uintptr) int
	cfDictionaryMutableCopy func(alloc uintptr, capacity int, d uintptr) uintptr
	cfArrayGetCount         func(a uintptr) int
	cfArrayGetValue         func(a uintptr, i int) uintptr
	cfGetTypeID             func(uintptr) uint
	cfArrayTypeID           func() uint
	cfDataTypeID            func() uint
	cfNumberTypeID          func() uint
	cfDataGetLength         func(uintptr) int
	cfDataGetBytePtr        func(uintptr) *byte
	cfNumberGetValue        func(n uintptr, kind int, out *int64) bool

	ioServiceMatching    func(name string) uintptr
	ioServiceGetMatching func(port uint32, matching uintptr, it *uint32) int32
	ioIteratorNext       func(it uint32) uint32
	ioObjectRelease      func(o uint32) int32
	ioEntryGetName       func(e uint32, buf *byte) int32
	ioEntryProperty      func(e uint32, key, alloc uintptr, opt uint32) uintptr
	ioServiceOpen        func(service, task, kind uint32, conn *uint32) int32
	ioConnectCall        func(conn, selector uint32, in *smcKeyData, inSize uintptr, out *smcKeyData, outSize *uintptr) int32

	reportCopyChannels func(group, subgroup uintptr, a, b, c uint64) uintptr
	reportMerge        func(a, b, nilArg uintptr)
	reportSubscribe    func(a, channels uintptr, out *uintptr, b uint64, c uintptr) uintptr
	reportSamples      func(sub, channels, nilArg uintptr) uintptr
	reportDelta        func(a, b, nilArg uintptr) uintptr
	reportGroup        func(ch uintptr) uintptr
	reportName         func(ch uintptr) uintptr
	reportUnit         func(ch uintptr) uintptr
	reportInteger      func(ch uintptr, i int32) int64
	reportStateCount   func(ch uintptr) int32
	reportStateName    func(ch uintptr, i int32) uintptr
	reportStateTime    func(ch uintptr, i int32) int64

	machHostSelf      func() uint32
	hostStatistics    func(host uint32, flavor int32, out *uint32, count *uint32) int32
	hostStatistics64  func(host uint32, flavor int32, out *vmStat64, count *uint32) int32
	sysctlByName      func(name string, old *byte, size *uintptr, new *byte, newSize uintptr) int32
	notifyRegister    func(name string, token *int32) uint32
	notifyGetState    func(token int32, state *uint64) uint32
	machTaskSelfValue uint32
)

const (
	utf8Encoding  = 0x08000100
	cfNumberInt64 = 4
)

func bind(lib uintptr, into any, name string) error {
	sym, err := purego.Dlsym(lib, name)
	if err != nil {
		return fmt.Errorf("%s is missing", name)
	}
	purego.RegisterFunc(into, sym)
	return nil
}

type binding struct {
	into any
	name string
}

func bindAll(path string, list []binding) error {
	lib, err := purego.Dlopen(path, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("%s can't be opened", path)
	}
	for _, b := range list {
		if err := bind(lib, b.into, b.name); err != nil {
			return err
		}
	}
	return nil
}

func loadSystem() error {
	err := bindAll(libSystem, []binding{
		{&machHostSelf, "mach_host_self"},
		{&hostStatistics, "host_statistics"},
		{&hostStatistics64, "host_statistics64"},
		{&sysctlByName, "sysctlbyname"},
		{&notifyRegister, "notify_register_check"},
		{&notifyGetState, "notify_get_state"},
	})
	if err != nil {
		return err
	}
	lib, err := purego.Dlopen(libSystem, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	// mach_task_self() is a macro around this variable.
	sym, err := purego.Dlsym(lib, "mach_task_self_")
	if err != nil {
		return err
	}
	machTaskSelfValue = **(**uint32)(unsafe.Pointer(&sym))
	return nil
}

func loadFrameworks() error {
	err := bindAll(libCoreFoundation, []binding{
		{&cfRelease, "CFRelease"},
		{&cfStringCreate, "CFStringCreateWithCString"},
		{&cfStringGetCString, "CFStringGetCString"},
		{&cfDictionaryGetValue, "CFDictionaryGetValue"},
		{&cfDictionaryGetCount, "CFDictionaryGetCount"},
		{&cfDictionaryMutableCopy, "CFDictionaryCreateMutableCopy"},
		{&cfArrayGetCount, "CFArrayGetCount"},
		{&cfArrayGetValue, "CFArrayGetValueAtIndex"},
		{&cfGetTypeID, "CFGetTypeID"},
		{&cfArrayTypeID, "CFArrayGetTypeID"},
		{&cfDataTypeID, "CFDataGetTypeID"},
		{&cfNumberTypeID, "CFNumberGetTypeID"},
		{&cfDataGetLength, "CFDataGetLength"},
		{&cfDataGetBytePtr, "CFDataGetBytePtr"},
		{&cfNumberGetValue, "CFNumberGetValue"},
	})
	if err != nil {
		return err
	}
	return bindAll(libIOKit, []binding{
		{&ioServiceMatching, "IOServiceMatching"},
		{&ioServiceGetMatching, "IOServiceGetMatchingServices"},
		{&ioIteratorNext, "IOIteratorNext"},
		{&ioObjectRelease, "IOObjectRelease"},
		{&ioEntryGetName, "IORegistryEntryGetName"},
		{&ioEntryProperty, "IORegistryEntryCreateCFProperty"},
		{&ioServiceOpen, "IOServiceOpen"},
		{&ioConnectCall, "IOConnectCallStructMethod"},
	})
}

func loadReport() error {
	return bindAll(libIOReport, []binding{
		{&reportCopyChannels, "IOReportCopyChannelsInGroup"},
		{&reportMerge, "IOReportMergeChannels"},
		{&reportSubscribe, "IOReportCreateSubscription"},
		{&reportSamples, "IOReportCreateSamples"},
		{&reportDelta, "IOReportCreateSamplesDelta"},
		{&reportGroup, "IOReportChannelGetGroup"},
		{&reportName, "IOReportChannelGetChannelName"},
		{&reportUnit, "IOReportChannelGetUnitLabel"},
		{&reportInteger, "IOReportSimpleGetIntegerValue"},
		{&reportStateCount, "IOReportStateGetCount"},
		{&reportStateName, "IOReportStateGetNameForIndex"},
		{&reportStateTime, "IOReportStateGetResidency"},
	})
}

// keyCache holds the few strings used as dictionary keys. They live as long as
// the program.
var keyCache = map[string]uintptr{}

func key(s string) uintptr {
	if k, ok := keyCache[s]; ok {
		return k
	}
	k := cfStringCreate(0, s, utf8Encoding)
	keyCache[s] = k
	return k
}

func goString(s uintptr) string {
	if s == 0 {
		return ""
	}
	buf := make([]byte, 256)
	if !cfStringGetCString(s, &buf[0], len(buf), utf8Encoding) {
		return ""
	}
	if i := slices.Index(buf, 0); i >= 0 {
		buf = buf[:i]
	}
	return string(buf)
}

func cfInt(n uintptr) (int64, bool) {
	if n == 0 || cfGetTypeID(n) != cfNumberTypeID() {
		return 0, false
	}
	var v int64
	ok := cfNumberGetValue(n, cfNumberInt64, &v)
	return v, ok
}

func services(class string, each func(entry uint32, name string)) {
	matching := ioServiceMatching(class) // used up by the next call
	if matching == 0 {
		return
	}
	var it uint32
	if ioServiceGetMatching(0, matching, &it) != 0 {
		return
	}
	defer ioObjectRelease(it)
	for e := ioIteratorNext(it); e != 0; e = ioIteratorNext(it) {
		buf := make([]byte, 128)
		name := ""
		if ioEntryGetName(e, &buf[0]) == 0 {
			if i := slices.Index(buf, 0); i >= 0 {
				name = string(buf[:i])
			}
		}
		each(e, name)
		ioObjectRelease(e)
	}
}

func sysctlRaw(name string) []byte {
	var size uintptr
	if sysctlByName(name, nil, &size, nil, 0) != 0 || size == 0 || size > 4096 {
		return nil
	}
	buf := make([]byte, size)
	if sysctlByName(name, &buf[0], &size, nil, 0) != 0 {
		return nil
	}
	return buf[:min(int(size), len(buf))]
}

func sysctlString(name string) string {
	return strings.TrimRight(string(sysctlRaw(name)), "\x00")
}

func sysctlInt(name string) (int64, bool) {
	b := sysctlRaw(name)
	switch len(b) {
	case 4:
		return int64(*(*int32)(unsafe.Pointer(&b[0]))), true
	case 8:
		return *(*int64)(unsafe.Pointer(&b[0])), true
	}
	return 0, false
}

// sensors reads everything the Mac offers without admin rights.
type sensors struct {
	host     uint32
	pageSize int64
	still    Sample // what never changes

	sub, channels, prev uintptr
	prevAt              time.Time
	clocks              []float64

	smc                       uint32
	gpuKeys, cpuKeys, fanKeys []string
	smcInfo                   map[string]smcKeyData

	thermalToken int32
	hasThermal   bool

	cpuTicks  *[4]uint32
	swapIns   uint64
	swapAt    time.Time
	missing   []string
	gpuDevice bool
}

func openSensors() (*sensors, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := loadSystem(); err != nil {
		return nil, err
	}
	s := &sensors{host: machHostSelf(), smcInfo: map[string]smcKeyData{}}
	s.pageSize, _ = sysctlInt("hw.pagesize")
	if s.pageSize == 0 {
		return nil, errors.New("the page size can't be read")
	}
	s.still.Source = "sensors"
	s.still.Chip = sysctlString("machdep.cpu.brand_string")
	s.still.OS = sysctlString("kern.osproductversion")
	s.still.MemTotal, _ = sysctlInt("hw.memsize")
	s.hasThermal = notifyRegister("com.apple.system.thermalpressurelevel", &s.thermalToken) == 0
	if !s.hasThermal {
		s.miss("thermal pressure")
	}
	if err := loadFrameworks(); err != nil {
		s.miss("GPU, power and temperatures: " + err.Error())
		return s, nil
	}
	services("AGXAccelerator", func(e uint32, _ string) {
		s.gpuDevice = true
		if v := ioEntryProperty(e, key("gpu-core-count"), 0, 0); v != 0 {
			if n, ok := cfInt(v); ok {
				s.still.GPUCores = int(n)
			}
			cfRelease(v)
		}
	})
	// The clock table sits on the power manager's node.
	services("AppleARMIODevice", func(e uint32, name string) {
		if name != "pmgr" && name != "pmgr-child" || len(s.clocks) > 0 {
			return
		}
		if v := ioEntryProperty(e, key("voltage-states9"), 0, 0); v != 0 {
			s.clocks = clockTable(cfBytes(v))
			cfRelease(v)
		}
	})
	if err := s.openReport(); err != nil {
		s.miss("GPU clock and GPU, CPU power: " + err.Error())
	}
	if err := s.openSMC(); err != nil {
		s.miss("whole-Mac power, temperatures and fans: " + err.Error())
	}
	return s, nil
}

func (s *sensors) miss(what string) { s.missing = append(s.missing, what) }

func cfBytes(v uintptr) []byte {
	if v == 0 || cfGetTypeID(v) != cfDataTypeID() {
		return nil
	}
	n := cfDataGetLength(v)
	p := cfDataGetBytePtr(v)
	if n <= 0 || p == nil {
		return nil
	}
	return slices.Clone(unsafe.Slice(p, n))
}

func (s *sensors) openReport() error {
	if err := loadReport(); err != nil {
		return err
	}
	energy := reportCopyChannels(key("Energy Model"), 0, 0, 0, 0)
	gpu := reportCopyChannels(key("GPU Stats"), key("GPU Performance States"), 0, 0, 0)
	switch {
	case energy == 0 && gpu == 0:
		return errors.New("macOS lists no counters")
	case energy == 0:
		energy = gpu
	case gpu != 0:
		reportMerge(energy, gpu, 0)
		cfRelease(gpu)
	}
	wanted := cfDictionaryMutableCopy(0, cfDictionaryGetCount(energy), energy)
	cfRelease(energy)
	if wanted == 0 {
		return errors.New("the counter list can't be copied")
	}
	s.sub = reportSubscribe(0, wanted, &s.channels, 0, 0)
	if s.sub == 0 || s.channels == 0 {
		s.sub = 0
		return errors.New("macOS refused the counters")
	}
	s.prev = reportSamples(s.sub, s.channels, 0)
	s.prevAt = time.Now()
	return nil
}

func (s *sensors) openSMC() error {
	services("AppleSMC", func(e uint32, name string) {
		if name == "AppleSMCKeysEndpoint" && s.smc == 0 {
			var conn uint32
			if ioServiceOpen(e, machTaskSelfValue, 0, &conn) == 0 {
				s.smc = conn
			}
		}
	})
	if s.smc == 0 {
		return errors.New("the controller doesn't answer")
	}
	info, ok := s.smcCall(smcKeyData{Key: fourCC("#KEY"), Command: smcReadInfo})
	if !ok {
		return errors.New("the controller lists no sensors")
	}
	count, ok := s.smcCall(smcKeyData{Key: fourCC("#KEY"), Size: info.Size, Type: info.Type, Command: smcReadValue})
	if !ok {
		return errors.New("the controller lists no sensors")
	}
	n := uint32(count.Bytes[0])<<24 | uint32(count.Bytes[1])<<16 | uint32(count.Bytes[2])<<8 | uint32(count.Bytes[3])
	for i := uint32(0); i < min(n, 10000); i++ {
		at, ok := s.smcCall(smcKeyData{Command: smcReadIndex, Index: i})
		if !ok {
			continue
		}
		k := fourCCName(at.Key)
		var list *[]string
		switch {
		case isGPUTempKey(k):
			list = &s.gpuKeys
		case isCPUTempKey(k):
			list = &s.cpuKeys
		case isFanKey(k):
			list = &s.fanKeys
		default:
			continue
		}
		if _, ok := s.smcRead(k); ok {
			*list = append(*list, k)
		}
	}
	return nil
}

func (s *sensors) smcCall(in smcKeyData) (smcKeyData, bool) {
	var out smcKeyData
	size := unsafe.Sizeof(out)
	if ioConnectCall(s.smc, 2, &in, unsafe.Sizeof(in), &out, &size) != 0 || out.Result != 0 {
		return out, false
	}
	return out, true
}

func (s *sensors) smcRead(k string) (float64, bool) {
	info, known := s.smcInfo[k]
	if !known {
		var ok bool
		if info, ok = s.smcCall(smcKeyData{Key: fourCC(k), Command: smcReadInfo}); !ok {
			return 0, false
		}
		s.smcInfo[k] = info
	}
	if info.Type != typeFloat || info.Size != 4 {
		return 0, false
	}
	out, ok := s.smcCall(smcKeyData{Key: fourCC(k), Size: info.Size, Type: info.Type, Attr: info.Attr, Command: smcReadValue})
	if !ok {
		return 0, false
	}
	out.Size, out.Type = info.Size, info.Type
	return smcFloat(out)
}

func (s *sensors) smcMany(keys []string) []float64 {
	var out []float64
	for _, k := range keys {
		if v, ok := s.smcRead(k); ok {
			out = append(out, v)
		}
	}
	return out
}

// read takes one sample. Rates cover the time since the call before.
func (s *sensors) read() Sample {
	out := s.still
	s.readHost(&out)
	if s.hasThermal {
		var level uint64
		if notifyGetState(s.thermalToken, &level) == 0 {
			out.Thermal = ptr(int(level))
		}
	}
	if s.smc != 0 {
		// Laptops report the total as PSTR. Some desktops leave that at zero.
		for _, k := range []string{"PSTR", "PDTR", "PD0R"} {
			if v, ok := s.smcRead(k); ok && v > 0 && v < 2000 {
				out.SystemWatts = &v
				break
			}
		}
		out.GPUTemp = averageTemp(s.smcMany(s.gpuKeys))
		out.CPUTemp = averageTemp(s.smcMany(s.cpuKeys))
		if rpm := s.smcMany(s.fanKeys); len(rpm) > 0 {
			out.Fans = len(rpm)
			if top := slices.Max(rpm); top >= 0 && top < 20000 {
				out.FanRPM = &top
			}
		}
	}
	if s.sub != 0 {
		s.readReport(&out)
	}
	if out.GPUPercent == nil && s.gpuDevice {
		out.GPUPercent = deviceBusy()
	}
	out.GPUWatts = checkPower(out.GPUWatts, out.SystemWatts)
	out.CPUWatts = checkPower(out.CPUWatts, out.SystemWatts)
	out.Missing = s.missing
	return out
}

func (s *sensors) readHost(out *Sample) {
	var ticks [4]uint32 // user, system, idle, nice
	n := uint32(len(ticks))
	if hostStatistics(s.host, 3, &ticks[0], &n) == 0 {
		if p := s.cpuTicks; p != nil {
			// Counters wrap at 32 bits, and so does the subtraction.
			d := [4]float64{}
			sum := 0.0
			for i := range ticks {
				d[i] = float64(ticks[i] - p[i])
				sum += d[i]
			}
			if sum > 0 {
				out.CPUPercent = ptr(100 * (sum - d[2]) / sum)
			}
		}
		s.cpuTicks = &ticks
	}
	var vm vmStat64
	n = uint32(unsafe.Sizeof(vm) / 4)
	if hostStatistics64(s.host, 4, &vm, &n) == 0 {
		out.MemUsed = ptr(vm.used() * s.pageSize)
		out.MemWired = ptr(int64(vm.Wired) * s.pageSize)
		out.MemPacked = ptr(int64(vm.Compressor) * s.pageSize)
		now := time.Now()
		if !s.swapAt.IsZero() && vm.SwapIns >= s.swapIns {
			if took := now.Sub(s.swapAt).Seconds(); took > 0 {
				out.SwapInRate = ptr(float64(vm.SwapIns-s.swapIns) * float64(s.pageSize) / took)
			}
		}
		s.swapIns, s.swapAt = vm.SwapIns, now
	}
	if v, ok := sysctlInt("kern.memorystatus_vm_pressure_level"); ok {
		out.MemPressure = ptr(int(v))
	}
	// struct xsw_usage: total, available, used, all 64-bit.
	if b := sysctlRaw("vm.swapusage"); len(b) >= 24 {
		out.SwapUsed = ptr(*(*int64)(unsafe.Pointer(&b[16])))
	}
}

func (s *sensors) readReport(out *Sample) {
	next := reportSamples(s.sub, s.channels, 0)
	at := time.Now()
	if next == 0 {
		return
	}
	prev, took := s.prev, at.Sub(s.prevAt)
	s.prev, s.prevAt = next, at
	if prev == 0 {
		return
	}
	defer cfRelease(prev)
	if took < 50*time.Millisecond {
		return
	}
	delta := reportDelta(prev, next, 0)
	if delta == 0 {
		return
	}
	defer cfRelease(delta)
	list := cfDictionaryGetValue(delta, key("IOReportChannels"))
	if list == 0 || cfGetTypeID(list) != cfArrayTypeID() {
		return
	}
	var gpu, cpu float64
	var haveGPU, haveCPU bool
	for i := range cfArrayGetCount(list) {
		ch := cfArrayGetValue(list, i)
		if ch == 0 {
			continue
		}
		group, name := goString(reportGroup(ch)), goString(reportName(ch))
		switch {
		case group == "GPU Stats" && name == "GPUPH":
			states := make([]state, 0, 20)
			for j := range reportStateCount(ch) {
				states = append(states, state{goString(reportStateName(ch, j)), reportStateTime(ch, j)})
			}
			out.GPUPercent, out.GPUMHz = busy(states, s.clocks)
		case group == "Energy Model" && name == "GPU Energy":
			if w, ok := watts(reportInteger(ch, 0), goString(reportUnit(ch)), took); ok {
				gpu, haveGPU = gpu+w, true
			}
		case group == "Energy Model" && strings.HasSuffix(name, "CPU Energy"):
			// Ultra chips list one of these per half.
			if w, ok := watts(reportInteger(ch, 0), goString(reportUnit(ch)), took); ok {
				cpu, haveCPU = cpu+w, true
			}
		}
	}
	if haveGPU {
		out.GPUWatts = &gpu
	}
	// From macOS 27 this counter can stand still. A CPU never draws exactly
	// nothing, so zero means there is no reading.
	if haveCPU && cpu > 0 {
		out.CPUWatts = &cpu
	}
}

// deviceBusy is the GPU driver's own figure, for when IOReport has none.
func deviceBusy() *float64 {
	var out *float64
	services("AGXAccelerator", func(e uint32, _ string) {
		stats := ioEntryProperty(e, key("PerformanceStatistics"), 0, 0)
		if stats == 0 {
			return
		}
		defer cfRelease(stats)
		if n, ok := cfInt(cfDictionaryGetValue(stats, key("Device Utilization %"))); ok && n >= 0 && n <= 100 {
			out = ptr(float64(n))
		}
	})
	return out
}
