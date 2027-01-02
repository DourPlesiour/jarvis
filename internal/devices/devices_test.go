package devices

import (
	"testing"

	"jarvis/internal/winx"
)

var sample = []winx.PnpDevice{
	{ID: `PCI\VEN_1022`, Parent: `ACPI\X`, Name: "AMD USB Host Controller", Class: "USB", Service: "USBXHCI"},
	{ID: `USB\ROOT_HUB30\1`, Parent: `PCI\VEN_1022`, Name: "USB Root Hub", Class: "USB", Service: "USBHUB3"},
	{ID: `USB\VID_1&PID_1\HEAD`, Parent: `USB\ROOT_HUB30\1`, Name: "USB Composite Device", BusName: "My Headset", Class: "USB"},
	{ID: `USB\VID_1&PID_1&MI_00\A`, Parent: `USB\VID_1&PID_1\HEAD`, Name: "USB Audio", Class: "MEDIA"},
	{ID: `USB\VID_2&PID_1\KB`, Parent: `USB\ROOT_HUB30\1`, Name: "USB Composite Device", BusName: "Keys", Class: "USB"},
	{ID: `HID\KB`, Parent: `USB\VID_2&PID_1\KB`, Name: "HID Keyboard Device", Class: "Keyboard"},
	{ID: `USB\VID_3\STICK`, Parent: `USB\ROOT_HUB30\1`, Name: "USB Mass Storage", Class: "USB"},
	{ID: `USBSTOR\DISK\1`, Parent: `USB\VID_3\STICK`, Name: "Stick", Class: "DiskDrive"},
	{ID: `SCSI\DISK\SYS`, Parent: `PCI\NVME`, Name: "System disk", Class: "DiskDrive"},
	{ID: `PCI\NET`, Parent: `ACPI\X`, Name: "Ethernet", Class: "Net", Problem: 22},
	{ID: `SWD\WAN`, Name: "WAN Miniport", Class: "Net"},
	{ID: `PCI\GPU`, Name: "Graphics card", Class: "Display"},
	{ID: `BTH\MS_RFCOMM\1`, Name: "Bluetooth enumerator", Class: "Bluetooth"},
}

func TestWhatMayBeTurnedOff(t *testing.T) {
	list := List(sample)
	for id, want := range map[string]bool{`USB\VID_1&PID_1\HEAD`: true, `USB\VID_1&PID_1&MI_00\A`: true, `PCI\NET`: true,
		`PCI\VEN_1022`: false, `USB\ROOT_HUB30\1`: false, `USB\VID_2&PID_1\KB`: false, `HID\KB`: false, `USB\VID_3\STICK`: false,
		`USBSTOR\DISK\1`: false, `SCSI\DISK\SYS`: false, `PCI\GPU`: false} {
		d, ok := Find(list, id)
		if !ok || d.CanToggle != want || (!want && d.Why == "") {
			t.Errorf("%s: %+v (found %v), want toggle %v", id, d, ok, want)
		}
	}
	if d, _ := Find(list, `USBSTOR\DISK\1`); d.EjectID != `USB\VID_3\STICK` {
		t.Errorf("the stick must be ejectable: %+v", d)
	}
	if d, _ := Find(list, `SCSI\DISK\SYS`); d.EjectID != "" {
		t.Errorf("the system disk must not be: %+v", d)
	}
	if d, _ := Find(list, `USB\VID_1&PID_1\HEAD`); d.Name != "My Headset" {
		t.Errorf("name: %+v", d)
	}
	if _, ok := Find(list, `SWD\WAN`); ok {
		t.Error("software adapters must be left out")
	}
}

func TestParseBoard(t *testing.T) {
	rec := func(typ byte, body []byte, texts ...string) []byte {
		out := append([]byte{typ, byte(4 + len(body)), 0, 0}, body...)
		for _, s := range texts {
			out = append(append(out, s...), 0)
		}
		if len(texts) == 0 {
			out = append(out, 0)
		}
		return append(out, 0)
	}
	mem := make([]byte, 0x22-4)
	mem[0x0D-4], mem[0x10-4], mem[0x20-4], mem[0x21-4] = 0x20, 1, 0x80, 0x0C // 8192 MB, 3200
	raw := make([]byte, 8)
	raw = append(raw, rec(0, []byte{1, 2, 0, 0, 3}, "AMI", "F18", "05/21/2025")...)
	raw = append(raw, rec(2, []byte{1, 2}, "Gigabyte", "B550M K")...)
	raw = append(raw, rec(32, nil)...)
	raw = append(raw, rec(17, mem, "DIMM 0")...)
	raw = append(raw, rec(17, make([]byte, 0x22-4))...)
	raw = append(raw, rec(127, nil)...)
	b := ParseBoard(raw)
	if b.Model != "B550M K" || b.BIOS != "F18" || b.BIOSDate != "2025-05-21" {
		t.Fatalf("%+v", b)
	}
	if len(b.Memory) != 2 || b.Memory[0].MB != 8192 || b.Memory[0].Speed != 3200 || b.Memory[1].MB != 0 {
		t.Fatalf("%+v", b.Memory)
	}
	for i := range raw { // cut anywhere: no crash
		ParseBoard(raw[:i])
	}
}
