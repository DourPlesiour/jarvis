// Package devices sorts what is connected to the computer into plain groups
// and decides what may be turned off. Turning off a keyboard, a disk or the
// screen could lock you out, so those are never offered.
package devices

import (
	"sort"
	"strings"

	"jarvis/internal/winx"
)

// Device is one connected device.
type Device struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Maker     string `json:"maker"`
	Group     string `json:"group"`
	Status    string `json:"status"` // on | off | problem
	Problem   uint32 `json:"problem,omitempty"`
	CanToggle bool   `json:"canToggle"`
	Why       string `json:"why,omitempty"` // why it can't be turned off
	EjectID   string `json:"ejectId,omitempty"`
}

const turnedOff = 22

var groups = map[string]string{
	"media": "sound", "bluetooth": "bluetooth", "camera": "camera", "image": "camera", "keyboard": "input", "mouse": "input",
	"net": "network", "display": "screen", "monitor": "screen", "diskdrive": "storage", "cdrom": "storage", "printer": "printer",
	"usb": "usb", "hdc": "board", "scsiadapter": "board", "processor": "board",
}

// Groups in the order they are shown.
var Groups = []string{"sound", "bluetooth", "usb", "camera", "input", "network", "screen", "storage", "printer", "board"}

func up(s string) string { return strings.ToUpper(s) }

func isHub(d winx.PnpDevice) bool {
	s := strings.ToLower(d.Service)
	return strings.HasPrefix(s, "usbhub") || strings.Contains(up(d.ID), `\ROOT_HUB`) || strings.Contains(strings.ToLower(d.Name), "hub")
}

func isController(d winx.PnpDevice) bool { return strings.HasPrefix(up(d.ID), `PCI\`) }

// software devices have no plug and no chip
func isSoftware(d winx.PnpDevice) bool {
	id := up(d.ID)
	return strings.HasPrefix(id, `SWD\`) || strings.HasPrefix(id, `ROOT\`) || strings.HasPrefix(id, `BTH\MS_`) || strings.HasPrefix(id, `HTREE\`)
}

type tree struct {
	byID map[string]winx.PnpDevice
	kids map[string][]string
}

func newTree(all []winx.PnpDevice) tree {
	t := tree{map[string]winx.PnpDevice{}, map[string][]string{}}
	for _, d := range all {
		t.byID[up(d.ID)] = d
		t.kids[up(d.Parent)] = append(t.kids[up(d.Parent)], up(d.ID))
	}
	return t
}

// holds reports whether the device or anything behind it has one of these classes.
func (t tree) holds(id string, depth int, classes ...string) bool {
	for _, c := range classes {
		if strings.EqualFold(t.byID[id].Class, c) {
			return true
		}
	}
	if depth > 20 {
		return true // never expected; be careful
	}
	for _, k := range t.kids[id] {
		if t.holds(k, depth+1, classes...) {
			return true
		}
	}
	return false
}

// usbRoot finds the USB plug a disk hangs on, or "".
func (t tree) usbRoot(d winx.PnpDevice) string {
	for i := 0; i < 20; i++ {
		if strings.HasPrefix(up(d.ID), `USB\`) {
			if isHub(d) {
				return ""
			}
			return d.ID
		}
		p, ok := t.byID[up(d.Parent)]
		if !ok {
			return ""
		}
		d = p
	}
	return ""
}

func (t tree) protect(d winx.PnpDevice) string {
	id := up(d.ID)
	switch strings.ToLower(d.Class) {
	case "display", "monitor":
		return "You would lose the picture"
	case "processor", "hdc", "scsiadapter":
		return "The computer needs it to run"
	}
	if isHub(d) || (strings.EqualFold(d.Class, "USB") && isController(d)) {
		return "Other devices hang on it, such as your keyboard"
	}
	if t.holds(id, 0, "DiskDrive", "Volume", "CDROM") {
		return "It holds files. Eject it instead if it is a USB drive"
	}
	if t.holds(id, 0, "Keyboard", "Mouse") {
		return "You need a keyboard and mouse to turn it on again"
	}
	return ""
}

// List groups the devices worth showing.
func List(all []winx.PnpDevice) []Device {
	t := newTree(all)
	out := []Device{}
	seen := map[string]bool{}
	for _, d := range all {
		class := strings.ToLower(d.Class)
		g := groups[class]
		if g == "" && d.Problem != 0 && d.Problem != turnedOff && !isSoftware(d) {
			g = "board" // something without a driver: worth knowing
		}
		if g == "" || strings.HasPrefix(up(d.ID), `SW\`) || isSoftware(d) && class != "media" && class != "camera" {
			continue
		}
		if g == "bluetooth" {
			id := up(d.ID)
			if !strings.HasPrefix(id, `USB\`) && !strings.HasPrefix(id, `PCI\`) && !strings.HasPrefix(id, `BTHENUM\DEV_`) && !strings.HasPrefix(id, `BTHLE\DEV_`) {
				continue // Windows' own parts and single services
			}
		}
		x := Device{ID: d.ID, Name: d.Name, Maker: d.Maker, Group: g, Status: "on", Problem: d.Problem}
		if b := d.BusName; b != "" && (class == "usb" || class == "keyboard" || class == "mouse") {
			x.Name = b
		}
		// keyboards and mice carry their name on the plug they belong to
		if g == "input" {
			p := t.byID[up(d.Parent)]
			for i := 0; i < 3 && p.ID != ""; i++ {
				if p.BusName != "" && !isHub(p) {
					x.Name = p.BusName
				}
				p = t.byID[up(p.Parent)]
			}
			x.Name += map[string]string{"keyboard": " (keyboard)", "mouse": " (mouse)"}[class]
		}
		if strings.HasPrefix(x.Maker, "(") {
			x.Maker = ""
		}
		if class == "processor" || g == "input" {
			if seen[g+x.Name] {
				continue
			}
			seen[g+x.Name] = true
		}
		if d.Problem == turnedOff {
			x.Status, x.CanToggle = "off", true
		} else {
			if d.Problem != 0 {
				x.Status = "problem"
			}
			x.Why = t.protect(d)
			x.CanToggle = x.Why == ""
		}
		if class == "diskdrive" {
			x.EjectID = t.usbRoot(d)
		}
		out = append(out, x)
	}
	rank := map[string]int{}
	for i, g := range Groups {
		rank[g] = i
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return rank[out[i].Group] < rank[out[j].Group]
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// Find returns a listed device by id.
func Find(list []Device, id string) (Device, bool) {
	for _, d := range list {
		if strings.EqualFold(d.ID, id) {
			return d, true
		}
	}
	return Device{}, false
}
