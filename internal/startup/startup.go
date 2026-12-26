// Package startup lists and toggles programs that start when you sign in.
// Entries are enabled/disabled exactly as Task Manager does (StartupApproved
// flags); nothing is deleted and Windows services are never touched.
package startup

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"jarvis/internal/winx"
)

// Entry adds safety guidance to a startup entry.
type Entry struct {
	winx.StartupEntry
	Important bool   `json:"important"`
	Warning   string `json:"warning"`
	Impact    string `json:"impact"`
}

var importantMarkers = []struct{ token, why string }{
	{"securityhealth", "Windows Security notifications"},
	{"windows defender", "Windows Security"},
	{"windowsdefender", "Windows Security"},
	{"msmpeng", "Windows Security"},
	{"realtek", "audio driver component"},
	{"rtkaud", "audio driver component"},
	{"igfx", "Intel graphics driver component"},
	{"intel", "Intel driver component"},
	{"nvidia", "NVIDIA graphics driver component"},
	{"amd", "AMD driver component"},
	{"radeon", "AMD graphics driver component"},
	{"synaptics", "touchpad driver"},
	{"elan", "touchpad driver"},
	{"dolby", "audio driver component"},
	{"waves", "audio driver component"},
	{"maxxaudio", "audio driver component"},
	{"conexant", "audio driver component"},
	{"bluetooth", "Bluetooth support"},
	{"norton", "antivirus"}, {"mcafee", "antivirus"}, {"avast", "antivirus"}, {"avg", "antivirus"},
	{"bitdefender", "antivirus"}, {"kaspersky", "antivirus"}, {"eset", "antivirus"}, {"malwarebytes", "antivirus"},
	{"sophos", "antivirus"}, {"trend micro", "antivirus"}, {"webroot", "antivirus"},
	{"onedrive", "OneDrive file sync"},
	{"ctfmon", "Windows keyboard/input"},
}

func classify(e winx.StartupEntry) Entry {
	out := Entry{StartupEntry: e, Impact: "Not available"}
	hay := strings.ToLower(e.Name + " " + e.Command + " " + e.Publisher)
	for _, m := range importantMarkers {
		if strings.Contains(hay, m.token) {
			out.Important = true
			out.Warning = "This looks like " + m.why + ". Disabling it may stop hardware, security or sync features from working until you turn it back on."
			break
		}
	}
	if strings.Contains(strings.ToLower(e.Publisher), "microsoft") && !out.Important {
		out.Important = true
		out.Warning = "Published by Microsoft. Disabling it may affect a Windows feature."
	}
	if !e.ExeExists && e.Exe != "" {
		out.Warning = strings.TrimSpace(out.Warning + " The program file couldn't be found — this entry may be left over from removed software.")
	}
	switch {
	case e.ExeSize > 50<<20:
		out.Impact = "Large program (" + sizeLabel(e.ExeSize) + ")"
	case e.ExeSize > 0:
		out.Impact = "Program size " + sizeLabel(e.ExeSize)
	}
	return out
}

func sizeLabel(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.0f KB", float64(n)/1024)
}

// List returns startup entries, important ones first.
func List() []Entry {
	raw := winx.StartupEntries()
	out := make([]Entry, 0, len(raw))
	for _, e := range raw {
		out = append(out, classify(e))
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// SetEnabled toggles an entry. Disabling an important entry requires ack.
func SetEnabled(id string, enabled, ack bool) error {
	if !enabled {
		for _, e := range List() {
			if e.ID == id && e.Important && !ack {
				return errors.New("confirm the warning to disable this entry")
			}
		}
	}
	return winx.SetStartupEnabled(id, enabled)
}
