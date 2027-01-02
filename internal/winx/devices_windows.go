//go:build windows

package winx

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modCfgmgr    = windows.NewLazySystemDLL("cfgmgr32.dll")
	modBluetooth = windows.NewLazySystemDLL("bluetoothapis.dll")
	modDxva2     = windows.NewLazySystemDLL("dxva2.dll")

	procCMGetParent      = modCfgmgr.NewProc("CM_Get_Parent")
	procCMGetDeviceID    = modCfgmgr.NewProc("CM_Get_Device_IDW")
	procCMLocate         = modCfgmgr.NewProc("CM_Locate_DevNodeW")
	procCMEject          = modCfgmgr.NewProc("CM_Request_Device_EjectW")
	procShellExecuteEx   = modShell32.NewProc("ShellExecuteExW")
	procFirmwareTable    = modKernel32.NewProc("GetSystemFirmwareTable")
	procBTFindFirst      = modBluetooth.NewProc("BluetoothFindFirstDevice")
	procBTFindNext       = modBluetooth.NewProc("BluetoothFindNextDevice")
	procBTFindClose      = modBluetooth.NewProc("BluetoothFindDeviceClose")
	procBTRemove         = modBluetooth.NewProc("BluetoothRemoveDevice")
	procEnumMonitors     = pmUser32.NewProc("EnumDisplayMonitors")
	procMonitorCount     = modDxva2.NewProc("GetNumberOfPhysicalMonitorsFromHMONITOR")
	procMonitorList      = modDxva2.NewProc("GetPhysicalMonitorsFromHMONITOR")
	procMonitorDestroy   = modDxva2.NewProc("DestroyPhysicalMonitor")
	procMonitorGetBright = modDxva2.NewProc("GetMonitorBrightness")
	procMonitorSetBright = modDxva2.NewProc("SetMonitorBrightness")
)

// what Windows says about a device barely changes, and asking is slow
var pnpKnown struct {
	sync.Mutex
	at  time.Time
	all map[string]PnpDevice
}

// PnpDevices lists every device that is connected now.
func PnpDevices() ([]PnpDevice, error) {
	set, err := windows.SetupDiGetClassDevsEx(nil, "", 0, windows.DIGCF_PRESENT|windows.DIGCF_ALLCLASSES, 0, "")
	if err != nil {
		return nil, err
	}
	defer set.Close()
	busName := windows.DEVPROPKEY{FmtID: windows.DEVPROPGUID(guid("540B947E-8B40-45BC-A8A2-6A0B894CBDA2")), PID: 4}
	pnpKnown.Lock()
	defer pnpKnown.Unlock()
	if time.Since(pnpKnown.at) > 5*time.Minute {
		pnpKnown.at, pnpKnown.all = time.Now(), nil
	}
	seen := map[string]PnpDevice{}
	var out []PnpDevice
	for i := 0; ; i++ {
		data, err := set.EnumDeviceInfo(i)
		if err != nil {
			if err == windows.ERROR_NO_MORE_ITEMS {
				break
			}
			continue
		}
		id, err := set.DeviceInstanceID(data)
		if err != nil {
			continue
		}
		var status, problem uint32
		if windows.CM_Get_DevNode_Status(&status, &problem, data.DevInst, 0) != nil || status&0x400 == 0 { // DN_HAS_PROBLEM
			problem = 0
		}
		if d, ok := pnpKnown.all[id]; ok {
			d.Problem = problem
			seen[id], out = d, append(out, d)
			continue
		}
		text := func(p windows.SPDRP) string {
			v, err := set.DeviceRegistryProperty(data, p)
			if err != nil {
				return ""
			}
			s, _ := v.(string)
			return strings.TrimSpace(s)
		}
		d := PnpDevice{ID: id, Name: text(windows.SPDRP_FRIENDLYNAME), Maker: text(windows.SPDRP_MFG), Class: text(windows.SPDRP_CLASS), Service: text(windows.SPDRP_SERVICE)}
		if d.Name == "" {
			d.Name = text(windows.SPDRP_DEVICEDESC)
		}
		if v, err := windows.SetupDiGetDeviceProperty(set, data, &busName); err == nil {
			d.BusName, _ = v.(string)
			d.BusName = strings.TrimSpace(d.BusName)
		}
		d.Problem = problem
		var parent uint32
		if r, _, _ := procCMGetParent.Call(uintptr(unsafe.Pointer(&parent)), uintptr(data.DevInst), 0); r == 0 {
			buf := make([]uint16, 512)
			if r, _, _ := procCMGetDeviceID.Call(uintptr(parent), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0); r == 0 {
				d.Parent = windows.UTF16ToString(buf)
			}
		}
		seen[id], out = d, append(out, d)
	}
	pnpKnown.all = seen
	return out, nil
}

type shellExecInfo struct {
	Size     uint32
	Mask     uint32
	Hwnd     uintptr
	Verb     *uint16
	File     *uint16
	Params   *uint16
	Dir      *uint16
	Show     int32
	InstApp  uintptr
	IDList   uintptr
	Class    *uint16
	KeyClass uintptr
	HotKey   uint32
	Icon     uintptr
	Process  windows.Handle
}

// runAsAdmin runs a Windows tool after the "Do you want to allow…" question.
func runAsAdmin(tool, args string) (uint32, error) {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(filepath.Join(os.Getenv("SystemRoot"), "System32", tool))
	params, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return 0, err
	}
	in := shellExecInfo{Mask: 0x40 | 0x400, Verb: verb, File: file, Params: params} // keep the process handle, no error box
	in.Size = uint32(unsafe.Sizeof(in))
	if r, _, e := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&in))); r == 0 {
		if e == windows.ERROR_CANCELLED {
			return 0, errors.New("you didn't give permission, so nothing was changed")
		}
		return 0, fmt.Errorf("Windows couldn't ask for permission: %v", e)
	}
	defer windows.CloseHandle(in.Process)
	if s, _ := windows.WaitForSingleObject(in.Process, 60000); s != windows.WAIT_OBJECT_0 {
		return 0, errors.New("Windows is taking longer than a minute. Check the device in a moment")
	}
	var code uint32
	windows.GetExitCodeProcess(in.Process, &code)
	return code, nil
}

// plainDeviceID refuses anything that could end the quoted argument.
func plainDeviceID(id string) bool {
	return id != "" && !strings.ContainsAny(id, "\"\r\n") && !strings.HasSuffix(id, `\`)
}

func pnputil(verb, id string) error {
	if !plainDeviceID(id) {
		return errors.New("unknown device")
	}
	code, err := runAsAdmin("pnputil.exe", "/"+verb+` "`+id+`"`)
	if err != nil {
		return err
	}
	switch code {
	case 0:
		return nil
	case 3010, 1641:
		return errors.New("this finishes when you restart the computer")
	}
	return fmt.Errorf("Windows refused (code %d)", code)
}

// SetDeviceEnabled turns a device on or off, as Device Manager does.
func SetDeviceEnabled(id string, on bool) error {
	if on {
		return pnputil("enable-device", id)
	}
	return pnputil("disable-device", id)
}

// RestartDevice turns a device off and on again.
func RestartDevice(id string) error { return pnputil("restart-device", id) }

// EjectDevice makes a USB device safe to unplug.
func EjectDevice(id string) error {
	p, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	var inst, veto uint32
	if r, _, _ := procCMLocate.Call(uintptr(unsafe.Pointer(&inst)), uintptr(unsafe.Pointer(p)), 0); r != 0 {
		return errors.New("that device isn't connected any more")
	}
	name := make([]uint16, 260)
	r, _, _ := procCMEject.Call(uintptr(inst), uintptr(unsafe.Pointer(&veto)), uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)), 0)
	if r != 0 || veto != 0 {
		return errors.New("it is still in use. Close the files and windows that use it, then try again")
	}
	return nil
}

// FirmwareTable returns the SMBIOS table: what the motherboard says about itself.
func FirmwareTable() []byte {
	const rsmb = 0x52534D42
	n, _, _ := procFirmwareTable.Call(rsmb, 0, 0, 0)
	if n == 0 || n > 1<<20 {
		return nil
	}
	b := make([]byte, n)
	if r, _, _ := procFirmwareTable.Call(rsmb, 0, uintptr(unsafe.Pointer(&b[0])), n); r == 0 || r > n {
		return nil
	}
	return b
}

type btDeviceInfo struct {
	Size          uint32
	Address       uint64
	Class         uint32
	Connected     int32
	Remembered    int32
	Authenticated int32
	LastSeen      windows.Systemtime
	LastUsed      windows.Systemtime
	Name          [248]uint16
}

func btKind(class uint32) string {
	major, minor := class>>8&0x1f, class>>2&0x3f
	switch {
	case major == 1:
		return "computer"
	case major == 2:
		return "phone"
	case major == 4:
		return "audio"
	case major == 5 && minor&0x10 != 0:
		return "keyboard"
	case major == 5 && minor&0x20 != 0:
		return "mouse"
	}
	return "other"
}

// BluetoothDevices lists paired devices.
func BluetoothDevices() []BluetoothDevice {
	out := []BluetoothDevice{}
	if procBTFindFirst.Find() != nil {
		return out
	}
	q := struct {
		Size                                                uint32
		Authenticated, Remembered, Unknown, Connected, Scan int32
		Timeout                                             uint8
		Radio                                               uintptr
	}{Authenticated: 1, Remembered: 1, Connected: 1}
	q.Size = uint32(unsafe.Sizeof(q))
	d := btDeviceInfo{}
	d.Size = uint32(unsafe.Sizeof(d))
	h, _, _ := procBTFindFirst.Call(uintptr(unsafe.Pointer(&q)), uintptr(unsafe.Pointer(&d)))
	if h == 0 {
		return out
	}
	defer procBTFindClose.Call(h)
	for {
		out = append(out, BluetoothDevice{Address: strconv.FormatUint(d.Address, 16), Name: windows.UTF16ToString(d.Name[:]), Kind: btKind(d.Class), Connected: d.Connected != 0})
		if r, _, _ := procBTFindNext.Call(h, uintptr(unsafe.Pointer(&d))); r == 0 {
			return out
		}
	}
}

// RemoveBluetoothDevice unpairs a device.
func RemoveBluetoothDevice(address string) error {
	a, err := strconv.ParseUint(address, 16, 64)
	if err != nil {
		return errors.New("unknown device")
	}
	if r, _, _ := procBTRemove.Call(uintptr(unsafe.Pointer(&a))); r != 0 {
		return errors.New("Windows couldn't remove this device")
	}
	return nil
}

type physicalMonitor struct {
	Handle uintptr
	Name   [128]uint16
}

var (
	screenMu    sync.Mutex // one question at a time: monitors answer slowly
	screenFound []uintptr
	screenCB    = sync.OnceValue(func() uintptr {
		return windows.NewCallback(func(m, dc, rc, data uintptr) uintptr {
			screenFound = append(screenFound, m)
			return 1
		})
	})
)

// eachScreen visits monitors in Windows' order until fn returns false.
func eachScreen(fn func(i int, m physicalMonitor) bool) {
	screenMu.Lock()
	defer screenMu.Unlock()
	screenFound = nil
	procEnumMonitors.Call(0, 0, screenCB(), 0)
	i, more := 0, true
	for _, hm := range screenFound {
		var n uint32
		if r, _, _ := procMonitorCount.Call(hm, uintptr(unsafe.Pointer(&n))); r == 0 || n == 0 || n > 16 {
			continue
		}
		list := make([]physicalMonitor, n)
		if r, _, _ := procMonitorList.Call(hm, uintptr(n), uintptr(unsafe.Pointer(&list[0]))); r == 0 {
			continue
		}
		for _, m := range list {
			if more {
				more = fn(i, m)
			}
			i++
			procMonitorDestroy.Call(m.Handle)
		}
	}
}

func brightness(h uintptr) (lo, cur, hi uint32, ok bool) {
	r, _, _ := procMonitorGetBright.Call(h, uintptr(unsafe.Pointer(&lo)), uintptr(unsafe.Pointer(&cur)), uintptr(unsafe.Pointer(&hi)))
	return lo, cur, hi, r != 0 && hi > lo
}

// Screens lists monitors with their brightness.
func Screens() []Screen {
	out := []Screen{}
	eachScreen(func(i int, m physicalMonitor) bool {
		s := Screen{Index: i, Name: windows.UTF16ToString(m.Name[:])}
		if lo, cur, hi, ok := brightness(m.Handle); ok {
			s.Supported, s.Brightness = true, int((cur-lo)*100/(hi-lo))
		}
		out = append(out, s)
		return true
	})
	return out
}

// SetBrightness sets a monitor's brightness in percent.
func SetBrightness(index, percent int) error {
	err := errors.New("that monitor isn't connected any more")
	eachScreen(func(i int, m physicalMonitor) bool {
		if i != index {
			return true
		}
		lo, _, hi, ok := brightness(m.Handle)
		err = errors.New("this monitor doesn't let Windows change its brightness")
		if ok {
			v := lo + uint32(max(0, min(100, percent)))*(hi-lo)/100
			if r, _, _ := procMonitorSetBright.Call(m.Handle, uintptr(v)); r != 0 {
				err = nil
			}
		}
		return false
	})
	return err
}
