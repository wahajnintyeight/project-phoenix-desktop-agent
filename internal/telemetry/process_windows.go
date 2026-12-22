package telemetry

import (
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procMemoryInfo = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

// Process is what this process is using. GPU use is not measured.
type Process struct {
	CPUSeconds float64 `json:"cpuSeconds"`
	WorkingMB  float64 `json:"workingMB"`
	HeapMB     float64 `json:"heapMB"`
	Goroutines int     `json:"goroutines"`
}

// ReadProcess samples CPU time and memory.
func ReadProcess() Process {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	p := Process{HeapMB: float64(m.HeapAlloc) / (1 << 20), Goroutines: runtime.NumGoroutine()}
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(windows.CurrentProcess(), &created, &exited, &kernel, &user) == nil {
		ticks := func(f windows.Filetime) float64 {
			return float64(uint64(f.HighDateTime)<<32|uint64(f.LowDateTime)) * float64(100*time.Nanosecond) / float64(time.Second)
		}
		p.CPUSeconds = ticks(kernel) + ticks(user)
	}
	var counters struct {
		Size, PageFaults                                                    uint32
		PeakWorking, Working, QuotaPeakPaged, QuotaPaged, QuotaPeakNonPaged uintptr
		QuotaNonPaged, Pagefile, PeakPagefile                               uintptr
	}
	counters.Size = uint32(unsafe.Sizeof(counters))
	if ok, _, _ := procMemoryInfo.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&counters)), uintptr(counters.Size)); ok != 0 {
		p.WorkingMB = float64(counters.Working) / (1 << 20)
	}
	return p
}
