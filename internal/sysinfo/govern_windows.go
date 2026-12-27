package sysinfo

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel    = windows.NewLazySystemDLL("kernel32.dll")
	timesAPI  = kernel.NewProc("GetSystemTimes")
	memoryAPI = kernel.NewProc("GlobalMemoryStatusEx")
	cpuJob    windows.Handle
)

func measure() (idle, total uint64, mem int, ok bool) {
	var k, u uint64
	var m struct {
		Size, Load uint32
		Data       [7]uint64
	}
	m.Size = uint32(unsafe.Sizeof(m))
	a, _, _ := timesAPI.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u)))
	b, _, _ := memoryAPI.Call(uintptr(unsafe.Pointer(&m)))
	return idle, k + u, int(m.Load), a != 0 && b != 0
}

// Only the engine and its child processes join this job. No kill-on-close flag.
func capEngine(percent int) error {
	if cpuJob == 0 && percent == 0 {
		return nil
	}
	h := cpuJob
	var err error
	if h == 0 {
		h, err = windows.CreateJobObject(nil, nil)
		if err != nil {
			return err
		}
		defer func() {
			if cpuJob == 0 {
				windows.CloseHandle(h)
			}
		}()
	}
	var info struct{ Flags, Rate uint32 }
	if percent > 0 {
		info.Flags = 1 | 4 // ENABLE | HARD_CAP
		info.Rate = uint32(percent * 100)
	}
	if _, err = windows.SetInformationJobObject(h, windows.JobObjectCpuRateControlInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return err
	}
	if cpuJob == 0 {
		if err = windows.AssignProcessToJobObject(h, windows.CurrentProcess()); err != nil {
			return err
		}
		cpuJob = h
	}
	return nil
}
