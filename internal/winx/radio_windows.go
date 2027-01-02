//go:build windows

package winx

import (
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Bluetooth and Wi-Fi switches, as in Windows' quick settings
// (Windows.Devices.Radios, called without any extra library).

var (
	modCombase       = windows.NewLazySystemDLL("combase.dll")
	procCreateString = modCombase.NewProc("WindowsCreateString")
	procDeleteString = modCombase.NewProc("WindowsDeleteString")
	procStringBuffer = modCombase.NewProc("WindowsGetStringRawBuffer")
	procGetFactory   = modCombase.NewProc("RoGetActivationFactory")
	iidRadioStatics  = guid("5FB6A12E-67CB-46AE-AAE9-65919F86EFF4")
	iidAsyncInfo     = guid("00000036-0000-0000-C000-000000000046")
	errRadios        = errors.New("Windows didn't answer about Bluetooth and Wi-Fi")
)

// wait finishes an IAsyncOperation and releases it.
func waitAsync(op comObj, result unsafe.Pointer) error {
	defer op.release()
	info := op.query(&iidAsyncInfo)
	if info == 0 {
		return errRadios
	}
	defer info.release()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		var st uint32
		info.call(7, uintptr(unsafe.Pointer(&st)))
		if st == 1 {
			if int32(op.call(8, uintptr(result))) < 0 {
				return errRadios
			}
			return nil
		}
		if st > 1 {
			return errRadios
		}
	}
	return errRadios
}

func eachRadio(fn func(r comObj, x Radio) error) error {
	return runOnMTA(func() error {
		name, _ := windows.UTF16FromString("Windows.Devices.Radios.Radio")
		var hs uintptr
		procCreateString.Call(uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)-1), uintptr(unsafe.Pointer(&hs)))
		defer procDeleteString.Call(hs)
		var st, op, list comObj
		if hr, _, _ := procGetFactory.Call(hs, uintptr(unsafe.Pointer(&iidRadioStatics)), uintptr(unsafe.Pointer(&st))); int32(hr) < 0 {
			return errRadios
		}
		defer st.release()
		if int32(st.call(6, uintptr(unsafe.Pointer(&op)))) < 0 {
			return errRadios
		}
		if err := waitAsync(op, unsafe.Pointer(&list)); err != nil {
			return err
		}
		defer list.release()
		var n uint32
		list.call(7, uintptr(unsafe.Pointer(&n)))
		for i := uint32(0); i < n; i++ {
			var r comObj
			if int32(list.call(6, uintptr(i), uintptr(unsafe.Pointer(&r)))) < 0 {
				continue
			}
			var state, kind, size uint32
			var rn uintptr
			r.call(9, uintptr(unsafe.Pointer(&state)))
			r.call(10, uintptr(unsafe.Pointer(&rn)))
			r.call(11, uintptr(unsafe.Pointer(&kind)))
			x := Radio{State: map[uint32]string{1: "on", 2: "off", 3: "disabled"}[state], Kind: map[uint32]string{1: "wifi", 2: "mobile", 3: "bluetooth"}[kind]}
			if x.State == "" {
				x.State = "unknown"
			}
			if p, _, _ := procStringBuffer.Call(rn, uintptr(unsafe.Pointer(&size))); p != 0 {
				x.Name = windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&p)))
			}
			procDeleteString.Call(rn)
			err := fn(r, x)
			r.release()
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// Radios lists the Bluetooth and Wi-Fi switches.
func Radios() ([]Radio, error) {
	out := []Radio{}
	err := eachRadio(func(_ comObj, x Radio) error {
		if x.Kind != "" {
			out = append(out, x)
		}
		return nil
	})
	return out, err
}

// SetRadio turns Bluetooth or Wi-Fi on or off.
func SetRadio(kind string, on bool) error {
	found := false
	err := eachRadio(func(r comObj, x Radio) error {
		if x.Kind != kind {
			return nil
		}
		found = true
		want := uintptr(2)
		if on {
			want = 1
		}
		var op comObj
		if int32(r.call(6, want, uintptr(unsafe.Pointer(&op)))) < 0 {
			return errRadios
		}
		var access uint32
		if err := waitAsync(op, unsafe.Pointer(&access)); err != nil {
			return err
		}
		if access != 1 {
			return errors.New("Windows doesn't allow this. Check Settings › Privacy & security › Radios")
		}
		return nil
	})
	if err == nil && !found {
		return errors.New("this computer doesn't have that switch")
	}
	return err
}
