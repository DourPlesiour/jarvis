package winx

import (
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// These read the output of the small macOS command-line tools Jarvis uses.
// They have no build tag, so they are tested on every system.

// parsePS reads `ps -axww -o pid=,rss=,time=,lstart=,comm=` (LC_ALL=C).
func parsePS(out string) []ProcessInfo {
	var list []ProcessInfo
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 9 {
			continue
		}
		pid, err := strconv.ParseUint(f[0], 10, 32)
		if err != nil {
			continue
		}
		rss, _ := strconv.ParseUint(f[1], 10, 64)
		started, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(f[3:8], " "), time.Local)
		if err != nil {
			continue
		}
		// the program is everything after the year; paths may hold spaces
		rest := line
		for i := 0; i < 8; i++ {
			rest = strings.TrimLeft(rest, " \t")
			if j := strings.IndexAny(rest, " \t"); j >= 0 {
				rest = rest[j:]
			}
		}
		p := strings.TrimSpace(rest)
		info := ProcessInfo{PID: uint32(pid), Name: p, CPUTime: cpuTime(f[2]), Memory: rss * 1024, Started: started.Unix(), Readable: true}
		if strings.HasPrefix(p, "/") {
			info.Path, info.Name = p, p[strings.LastIndex(p, "/")+1:]
		}
		list = append(list, info)
	}
	return list
}

// cpuTime reads "1:23.45", "61:02.10" or "1-02:03:04" into 100 ns units.
func cpuTime(s string) uint64 {
	var days float64
	if i := strings.IndexByte(s, '-'); i > 0 {
		days, _ = strconv.ParseFloat(s[:i], 64)
		s = s[i+1:]
	}
	total := 0.0
	for _, part := range strings.Split(s, ":") {
		v, _ := strconv.ParseFloat(part, 64)
		total = total*60 + v
	}
	return uint64((days*86400 + total) * 1e7)
}

var vmLine = regexp.MustCompile(`(?m)^"?([A-Za-z -]+)"?:\s+(\d+)\.`)
var vmPage = regexp.MustCompile(`page size of (\d+) bytes`)

// parseVMStat returns the memory that programs can still get, in bytes.
func parseVMStat(out string) uint64 {
	page := uint64(4096)
	if m := vmPage.FindStringSubmatch(out); m != nil {
		page, _ = strconv.ParseUint(m[1], 10, 64)
	}
	var pages uint64
	for _, m := range vmLine.FindAllStringSubmatch(out, -1) {
		switch m[1] {
		case "Pages free", "Pages inactive", "Pages speculative", "Pages purgeable":
			n, _ := strconv.ParseUint(m[2], 10, 64)
			pages += n
		}
	}
	return pages * page
}

var bootSec = regexp.MustCompile(`sec = (\d+)`)

// parseBootTime reads `sysctl -n kern.boottime`.
func parseBootTime(out string) time.Time {
	if m := bootSec.FindStringSubmatch(out); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return time.Unix(n, 0)
	}
	return time.Time{}
}

var idleNS = regexp.MustCompile(`"HIDIdleTime"\s*=\s*(\d+)`)

// parseIdle reads the time since the last key or mouse input from ioreg.
func parseIdle(out string) time.Duration {
	if m := idleNS.FindStringSubmatch(out); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return time.Duration(n)
	}
	return 0
}

var displayAwake = regexp.MustCompile(`(?m)^\s*PreventUserIdleDisplaySleep\s+1\b`)

// parseDisplayAwake reports whether a film, call or presentation keeps the
// screen on (`pmset -g assertions`).
func parseDisplayAwake(out string) bool { return displayAwake.MatchString(out) }

// plistValue returns the string that follows a key in an XML property list.
func plistValue(doc, key string) string {
	i := strings.Index(doc, "<key>"+key+"</key>")
	if i < 0 {
		return ""
	}
	rest := strings.TrimSpace(doc[i+len("<key>"+key+"</key>"):])
	if !strings.HasPrefix(rest, "<string>") {
		return ""
	}
	end := strings.Index(rest, "</string>")
	if end < 0 {
		return ""
	}
	var v struct {
		Text string `xml:",chardata"`
	}
	if xml.Unmarshal([]byte(rest[:end+len("</string>")]), &v) != nil {
		return ""
	}
	return strings.TrimSpace(v.Text)
}

// loginPlist is the file that starts a program when you sign in.
func loginPlist(label string, args []string) string {
	esc := func(s string) string {
		var b strings.Builder
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
	<key>Label</key><string>` + esc(label) + `</string>
	<key>RunAtLoad</key><true/>
	<key>ProcessType</key><string>Interactive</string>
	<key>ProgramArguments</key><array>
`)
	for _, a := range args {
		b.WriteString("\t\t<string>" + esc(a) + "</string>\n")
	}
	b.WriteString("\t</array>\n</dict></plist>\n")
	return b.String()
}

var macWords = strings.NewReplacer(
	"the Windows Recycle Bin", "the Trash", "Windows Recycle Bin", "Trash", "the Recycle Bin", "the Trash", "Recycle Bin", "Trash",
	"Windows Settings > Apps > Installed apps", "Finder: move the app to the Trash", "Windows Settings", "System Settings",
	"Windows Firewall", "the Mac firewall", "File Explorer", "Finder", "Explorer", "Finder", "Task Manager", "Activity Monitor",
	"in the system tray", "in the background", "Windows", "macOS", "this PC", "this Mac", "This PC", "This Mac", "your PC", "your Mac", "Your PC", "Your Mac",
	"the PC", "the Mac", "The PC", "The Mac")

// Local puts a message of Jarvis into the words of the system it runs on.
// Use it for Jarvis's own sentences only, never for file names.
func Local(s string) string {
	if !onMac {
		return s
	}
	return macWords.Replace(s)
}

// MacDirs describes a Mac to the Safety Guard.
func MacDirs(home, temp string) SystemDirs {
	return SystemDirs{Mac: true, SystemDrive: "/", SystemRoot: "/System", ProgramFiles: "/Applications", ProgramData: "/Library",
		UserProfile: home, UsersRoot: "/Users", AppData: home + "/Library", LocalAppData: home + "/Library/Application Support", Temp: temp, PublicDir: "/Users/Shared"}
}

// SystemProgram reports whether a running program belongs to macOS. It is
// always false for Windows programs.
func SystemProgram(name, path string) bool {
	switch name {
	case "kernel_task", "launchd", "WindowServer", "loginwindow", "Finder", "Dock", "SystemUIServer", "ControlCenter":
		return strings.HasPrefix(path, "/") || onMac
	}
	for _, d := range []string{"/System/", "/sbin/", "/usr/sbin/", "/usr/libexec/", "/usr/bin/", "/bin/", "/Library/Apple/"} {
		if strings.HasPrefix(path, d) {
			return true
		}
	}
	return false
}

// OpenArgs builds the arguments for the `open` tool.
func OpenArgs(target, args string, exists func(string) bool) []string {
	args = strings.TrimSpace(args)
	if args == "" {
		return []string{target}
	}
	file, rest := args, ""
	if args[0] == '"' {
		file, rest = SplitCommand(args)
	}
	if strings.HasPrefix(file, "/") && exists(file) && rest == "" {
		return []string{"-a", target, file}
	}
	return append([]string{"-a", target, "--args"}, strings.Fields(strings.ReplaceAll(args, `"`, ""))...)
}

// FilterExts turns "*.csv;*.xlsx" into csv, xlsx; any file gives nothing.
func FilterExts(filters []Filter) []string {
	var out []string
	for _, f := range filters {
		for _, p := range strings.Split(f.Pattern, ";") {
			p = strings.TrimSpace(p)
			if p == "*" || p == "*.*" {
				return nil
			}
			if e := strings.TrimPrefix(p, "*."); e != p && e != "" {
				out = append(out, e)
			}
		}
	}
	return out
}
