//go:build windows

package winx

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetProcessMemoryInfo = modKernel32.NewProc("K32GetProcessMemoryInfo")

type processMemoryCounters struct {
	Cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

func readProcess(h windows.Handle, p *ProcessInfo) {
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) == nil {
		p.CPUTime = fileTimeU64(kernel) + fileTimeU64(user)
		p.Started = int64(fileTimeU64(created))
		p.Readable = true
	}
	m := processMemoryCounters{Cb: uint32(unsafe.Sizeof(processMemoryCounters{}))}
	if r, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.Cb)); r != 0 {
		p.Memory = uint64(m.WorkingSetSize)
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
		p.Path = windows.UTF16ToString(buf[:n])
	}
}

// Processes lists running programs with processor time and memory use.
func Processes() ([]ProcessInfo, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var out []ProcessInfo
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == 0 {
			continue // idle
		}
		p := ProcessInfo{PID: e.ProcessID, Name: windows.UTF16ToString(e.ExeFile[:])}
		if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID); err == nil {
			readProcess(h, &p)
			windows.CloseHandle(h)
		}
		out = append(out, p)
	}
	return out, nil
}

// EndProcess ends one process. started must match the process's creation
// time, so a process id that Windows has reused is never ended by mistake.
func EndProcess(pid uint32, started int64) error {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return errors.New("Windows doesn't allow this program to be ended, or it has already closed")
	}
	defer windows.CloseHandle(h)
	var p ProcessInfo
	readProcess(h, &p)
	if !p.Readable || p.Started != started {
		return errors.New("that program has already closed")
	}
	return windows.TerminateProcess(h, 1)
}
