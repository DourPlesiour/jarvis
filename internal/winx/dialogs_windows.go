//go:build windows

package winx

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Native Windows "Common Item Dialog" (IFileOpenDialog / IFileSaveDialog)
// called through raw COM vtables so no extra dependencies are needed.

var (
	modOle32             = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInstance = modOle32.NewProc("CoCreateInstance")
	procCoUninitialize   = modOle32.NewProc("CoUninitialize")

	clsidFileOpenDialog             = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog              = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	clsidFileSaveDialog             = windows.GUID{Data1: 0xC0B4E2F3, Data2: 0xBA21, Data3: 0x4773, Data4: [8]byte{0x8D, 0xBA, 0x33, 0x5E, 0xC9, 0x46, 0xEB, 0x8B}}
	iidIFileSaveDialog              = windows.GUID{Data1: 0x84BCCD23, Data2: 0x5FDE, Data3: 0x4CDB, Data4: [8]byte{0xAE, 0xA4, 0xAF, 0x64, 0xB8, 0x3D, 0x78, 0xAB}}
	iidIShellItem                   = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
	procSHCreateItemFromParsingName = modShell32.NewProc("SHCreateItemFromParsingName")
)

const (
	fosOverwritePrompt  = 0x2
	fosPickFolders      = 0x20
	fosForceFileSystem  = 0x40
	fosAllowMultiSelect = 0x200
	fosPathMustExist    = 0x800
	fosFileMustExist    = 0x1000
	sigdnFileSysPath    = 0x80058000
	hresultCancelled    = 0x800704C7
)

// vtable indices
const (
	vtRelease        = 2
	vtShow           = 3
	vtSetFileTypes   = 4
	vtSetOptions     = 9
	vtGetOptions     = 10
	vtSetFolder      = 12
	vtSetFileName    = 15
	vtSetTitle       = 17
	vtGetResult      = 20
	vtSetDefaultExt  = 22
	vtGetResults     = 27
	vtItemGetDisplay = 5
	vtArrayGetCount  = 7
	vtArrayGetItemAt = 8
)

type comObj uintptr

// call runs a method of a COM object. The directive keeps variables whose
// address is passed on the heap: on the stack they could move during the call,
// and Windows would write its answer to the old place.
//
//go:uintptrescapes
func (o comObj) call(index int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(o))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(index)*unsafe.Sizeof(uintptr(0))))
	all := append([]uintptr{uintptr(o)}, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

func (o comObj) release() {
	if o != 0 {
		o.call(vtRelease)
	}
}

type filterSpec struct {
	Name *uint16
	Spec *uint16
}

func itemPath(item comObj) (string, error) {
	var p *uint16
	if hr := item.call(vtItemGetDisplay, sigdnFileSysPath, uintptr(unsafe.Pointer(&p))); hr != 0 || p == nil {
		return "", errors.New("the selected item is not a file-system location")
	}
	s := windows.UTF16PtrToString(p)
	windows.CoTaskMemFree(unsafe.Pointer(p))
	return s, nil
}

// runOnSTA runs fn on a dedicated OS thread initialised for COM (STA).
func runOnSTA(fn func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err != nil {
			if e, ok := err.(syscall.Errno); !ok || e != 1 { // S_FALSE = already initialised
				done <- err
				return
			}
		}
		defer procCoUninitialize.Call()
		done <- fn()
	}()
	return <-done
}

func setupDialog(dlg comObj, title, initial, defaultName string, filters []Filter, extraOpts uint32) {
	var opts uint32
	dlg.call(vtGetOptions, uintptr(unsafe.Pointer(&opts)))
	dlg.call(vtSetOptions, uintptr(opts|fosForceFileSystem|extraOpts))
	if title != "" {
		t, _ := windows.UTF16PtrFromString(title)
		dlg.call(vtSetTitle, uintptr(unsafe.Pointer(t)))
	}
	if len(filters) > 0 {
		specs := make([]filterSpec, len(filters))
		for i, f := range filters {
			specs[i].Name, _ = windows.UTF16PtrFromString(f.Name)
			specs[i].Spec, _ = windows.UTF16PtrFromString(f.Pattern)
		}
		dlg.call(vtSetFileTypes, uintptr(len(specs)), uintptr(unsafe.Pointer(&specs[0])))
		runtime.KeepAlive(specs)
	}
	if defaultName != "" {
		n, _ := windows.UTF16PtrFromString(defaultName)
		dlg.call(vtSetFileName, uintptr(unsafe.Pointer(n)))
	}
	if initial != "" {
		p16, _ := windows.UTF16PtrFromString(initial)
		var folder comObj
		if r, _, _ := procSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(p16)), 0, uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&folder))); r == 0 && folder != 0 {
			dlg.call(vtSetFolder, uintptr(folder))
			folder.release()
		}
	}
}

func showDialog(clsid, iid *windows.GUID, owner uintptr, setup func(comObj), collect func(comObj) error) error {
	return runOnSTA(func() error {
		var dlg comObj
		if r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(clsid)), 0, windows.CLSCTX_INPROC_SERVER,
			uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&dlg))); r != 0 || dlg == 0 {
			return errors.New("could not open the Windows file dialog")
		}
		defer dlg.release()
		setup(dlg)
		hr := dlg.call(vtShow, owner)
		if uint32(hr) == hresultCancelled {
			return ErrCancelled
		}
		if hr != 0 {
			return errors.New("the Windows file dialog failed to open")
		}
		return collect(dlg)
	})
}

// PickFolder shows the native folder picker.
func PickFolder(owner uintptr, title, initial string) (string, error) {
	var out string
	err := showDialog(&clsidFileOpenDialog, &iidIFileOpenDialog, owner,
		func(d comObj) { setupDialog(d, title, initial, "", nil, fosPickFolders|fosPathMustExist) },
		func(d comObj) error {
			var item comObj
			if d.call(vtGetResult, uintptr(unsafe.Pointer(&item))) != 0 || item == 0 {
				return ErrCancelled
			}
			defer item.release()
			p, err := itemPath(item)
			out = p
			return err
		})
	return out, err
}

// PickFiles shows the native open-file picker.
func PickFiles(owner uintptr, title string, multi bool, filters []Filter) ([]string, error) {
	var out []string
	opts := uint32(fosFileMustExist | fosPathMustExist)
	if multi {
		opts |= fosAllowMultiSelect
	}
	err := showDialog(&clsidFileOpenDialog, &iidIFileOpenDialog, owner,
		func(d comObj) { setupDialog(d, title, "", "", filters, opts) },
		func(d comObj) error {
			var arr comObj
			if d.call(vtGetResults, uintptr(unsafe.Pointer(&arr))) != 0 || arr == 0 {
				return ErrCancelled
			}
			defer arr.release()
			var n uint32
			arr.call(vtArrayGetCount, uintptr(unsafe.Pointer(&n)))
			for i := uint32(0); i < n; i++ {
				var item comObj
				if arr.call(vtArrayGetItemAt, uintptr(i), uintptr(unsafe.Pointer(&item))) == 0 && item != 0 {
					if p, err := itemPath(item); err == nil {
						out = append(out, p)
					}
					item.release()
				}
			}
			return nil
		})
	return out, err
}

// SaveFile shows the native save dialog (Windows asks before overwriting).
func SaveFile(owner uintptr, title, defaultName string, filters []Filter) (string, error) {
	var out string
	err := showDialog(&clsidFileSaveDialog, &iidIFileSaveDialog, owner,
		func(d comObj) {
			setupDialog(d, title, "", defaultName, filters, fosOverwritePrompt|fosPathMustExist)
			if len(filters) > 0 {
				ext := filters[0].Pattern
				if i := len("*."); len(ext) > i && ext[:i] == "*." {
					e, _ := windows.UTF16PtrFromString(ext[i:])
					d.call(vtSetDefaultExt, uintptr(unsafe.Pointer(e)))
				}
			}
		},
		func(d comObj) error {
			var item comObj
			if d.call(vtGetResult, uintptr(unsafe.Pointer(&item))) != 0 || item == 0 {
				return ErrCancelled
			}
			defer item.release()
			p, err := itemPath(item)
			out = p
			return err
		})
	return out, err
}
