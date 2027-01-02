//go:build windows

package winx

import "testing"

// Reads this computer and changes nothing.
func TestReadControls(t *testing.T) {
	out, err := AudioDevices()
	if err != nil {
		t.Logf("sound: %v", err)
	}
	for _, d := range out {
		t.Logf("sound %+v", d)
	}
	ss, err := AudioSessions()
	t.Logf("sessions %v %+v", err, ss)
	ds, err := PnpDevices()
	if err != nil || len(ds) == 0 {
		t.Fatalf("devices: %d %v", len(ds), err)
	}
	t.Logf("%d devices", len(ds))
	rs, err := Radios()
	t.Logf("radios %+v %v", rs, err)
	t.Logf("bluetooth %+v", BluetoothDevices())
	t.Logf("power %+v", GetPowerAbilities())
	t.Logf("firmware %d bytes", len(FirmwareTable()))
}

func TestDeviceIDs(t *testing.T) {
	for _, id := range []string{"", `a" /delete`, "a\nb", `a\`} {
		if plainDeviceID(id) {
			t.Errorf("%q must be refused", id)
		}
	}
	if !plainDeviceID(`USB\VID_046D&PID_C52B\5&1`) {
		t.Error("a normal id must be accepted")
	}
}
