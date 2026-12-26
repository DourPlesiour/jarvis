//go:build windows

package winx

import (
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const uninstallPath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`

type regRoot struct {
	hive   registry.Key
	access uint32
	label  string
}

var uninstallRoots = []regRoot{
	{registry.LOCAL_MACHINE, registry.WOW64_64KEY, "HKLM"},
	{registry.LOCAL_MACHINE, registry.WOW64_32KEY, "HKLM (32-bit)"},
	{registry.CURRENT_USER, 0, "HKCU"},
}

func regString(k registry.Key, name string) string {
	s, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

func regInt(k registry.Key, name string) uint64 {
	v, _, err := k.GetIntegerValue(name)
	if err != nil {
		return 0
	}
	return v
}

// UninstallEntries reads every program registered under the Uninstall keys
// (64-bit, 32-bit and per-user), skipping updates and system components.
func UninstallEntries() []UninstallEntry {
	seen := map[string]bool{}
	var out []UninstallEntry
	for _, root := range uninstallRoots {
		k, err := registry.OpenKey(root.hive, uninstallPath, registry.READ|root.access)
		if err != nil {
			continue
		}
		names, _ := k.ReadSubKeyNames(-1)
		for _, n := range names {
			sk, err := registry.OpenKey(k, n, registry.READ|root.access)
			if err != nil {
				continue
			}
			e := UninstallEntry{
				Key:             root.label + `\` + n,
				Name:            regString(sk, "DisplayName"),
				Version:         regString(sk, "DisplayVersion"),
				Publisher:       regString(sk, "Publisher"),
				InstallLocation: strings.Trim(regString(sk, "InstallLocation"), `"`),
				UninstallString: regString(sk, "UninstallString"),
				DisplayIcon:     regString(sk, "DisplayIcon"),
				EstimatedSizeKB: regInt(sk, "EstimatedSize"),
				Source:          root.label,
			}
			if d := regString(sk, "InstallDate"); len(d) == 8 {
				e.InstallDate = d[0:4] + "-" + d[4:6] + "-" + d[6:8]
			}
			system := regInt(sk, "SystemComponent") == 1
			parent := regString(sk, "ParentKeyName")
			release := strings.ToLower(regString(sk, "ReleaseType"))
			sk.Close()
			if e.Name == "" || system || parent != "" || release == "update" || release == "hotfix" || release == "security update" {
				continue
			}
			dedupe := strings.ToLower(e.Name + "|" + e.Version + "|" + root.label)
			if seen[dedupe] {
				continue
			}
			seen[dedupe] = true
			out = append(out, e)
		}
		k.Close()
	}
	return out
}

// StoreApps lists Microsoft Store / MSIX packages for the current user via PowerShell.
func StoreApps() ([]UninstallEntry, error) {
	script := `$ErrorActionPreference='SilentlyContinue'; Get-AppxPackage | Where-Object { -not $_.IsFramework -and $_.SignatureKind -ne 'System' -and -not $_.IsResourcePackage } | Select-Object Name,PackageFamilyName,Version,Publisher,InstallLocation,SignatureKind | ConvertTo-Json -Compress`
	cmd := hiddenCmd("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("reading Store apps: %w", err)
	}
	type pkg struct {
		Name, PackageFamilyName, Version, Publisher, InstallLocation string
		SignatureKind                                                any
	}
	var list []pkg
	trim := strings.TrimSpace(string(out))
	if trim == "" {
		return nil, nil
	}
	if strings.HasPrefix(trim, "{") {
		var one pkg
		if err := json.Unmarshal([]byte(trim), &one); err != nil {
			return nil, err
		}
		list = []pkg{one}
	} else if err := json.Unmarshal([]byte(trim), &list); err != nil {
		return nil, err
	}
	cn := regexp.MustCompile(`CN=([^,]+)`)
	var res []UninstallEntry
	for _, p := range list {
		pub := p.Publisher
		if m := cn.FindStringSubmatch(pub); m != nil {
			pub = strings.Trim(m[1], `"`)
		}
		name := p.Name
		if i := strings.Index(name, "."); i > 0 && i < len(name)-1 {
			name = name[i+1:]
		}
		res = append(res, UninstallEntry{Key: "Store\\" + p.PackageFamilyName, Name: prettifyPackageName(name), Version: p.Version,
			Publisher: pub, InstallLocation: p.InstallLocation, Source: "Microsoft Store"})
	}
	return res, nil
}

var camel = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func prettifyPackageName(n string) string {
	n = strings.ReplaceAll(n, ".", " ")
	return strings.TrimSpace(camel.ReplaceAllString(n, "$1 $2"))
}

type evtXML struct {
	System struct {
		EventID     int `xml:"EventID"`
		TimeCreated struct {
			SystemTime string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
		EventRecordID string `xml:"EventRecordID"`
	} `xml:"System"`
	Data []string `xml:"EventData>Data"`
}

var productRe = regexp.MustCompile(`Product:\s*(.+?)\s*--`)

// InstallerEvents reads Windows Installer install/removal events from the
// Application event log. These are confirmed records written by Windows.
func InstallerEvents(max int) ([]InstallerEvent, error) {
	if max <= 0 {
		max = 500
	}
	q := `*[System[Provider[@Name='MsiInstaller'] and (EventID=1033 or EventID=1034 or EventID=11707 or EventID=11724)]]`
	out, err := hiddenCmd("wevtutil.exe", "qe", "Application", "/q:"+q, "/f:xml", "/rd:true", "/c:"+strconv.Itoa(max)).Output()
	if err != nil {
		return nil, fmt.Errorf("reading the Windows Installer event log: %w", err)
	}
	dec := xml.NewDecoder(strings.NewReader("<Events>" + string(out) + "</Events>"))
	var res []InstallerEvent
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Event" {
			continue
		}
		var ev evtXML
		if dec.DecodeElement(&ev, &se) != nil {
			continue
		}
		t, _ := time.Parse(time.RFC3339Nano, ev.System.TimeCreated.SystemTime)
		ie := InstallerEvent{RecordID: ev.System.EventRecordID, EventID: ev.System.EventID, Time: t}
		switch ev.System.EventID {
		case 1033, 1034:
			if len(ev.Data) < 4 || strings.TrimSpace(ev.Data[3]) != "0" {
				continue // only successful operations
			}
			ie.Product, ie.Version = ev.Data[0], ev.Data[1]
			if len(ev.Data) > 4 {
				ie.Publisher = ev.Data[4]
			}
			ie.Removal = ev.System.EventID == 1034
		case 11707, 11724:
			if len(ev.Data) == 0 {
				continue
			}
			m := productRe.FindStringSubmatch(ev.Data[0])
			if m == nil {
				continue
			}
			ie.Product = m[1]
			ie.Removal = ev.System.EventID == 11724
		}
		if ie.Product != "" {
			res = append(res, ie)
		}
	}
	return res, nil
}

// ------------------------------------------------------------------ startup

type runSource struct {
	hive        registry.Key
	access      uint32
	path        string
	label       string
	scope       string
	approvedKey string
}

const approvedBase = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\`

var runSources = []runSource{
	{registry.CURRENT_USER, 0, `Software\Microsoft\Windows\CurrentVersion\Run`, "Registry: Run (current user)", "user", "Run"},
	{registry.LOCAL_MACHINE, registry.WOW64_64KEY, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "Registry: Run (all users)", "machine", "Run"},
	{registry.LOCAL_MACHINE, registry.WOW64_32KEY, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "Registry: Run (all users, 32-bit)", "machine", "Run32"},
}

func hiveName(h registry.Key) string {
	if h == registry.CURRENT_USER {
		return "HKCU"
	}
	return "HKLM"
}

func approvedState(hive registry.Key, sub, value string) (enabled bool, known bool) {
	k, err := registry.OpenKey(hive, approvedBase+sub, registry.READ|registry.WOW64_64KEY)
	if err != nil {
		return true, false
	}
	defer k.Close()
	b, _, err := k.GetBinaryValue(value)
	if err != nil || len(b) == 0 {
		return true, false
	}
	return b[0]&1 == 0, true
}

// StartupEntries lists Run-key and Startup-folder entries with their
// Task Manager enabled/disabled state.
func StartupEntries() []StartupEntry {
	var out []StartupEntry
	for _, src := range runSources {
		k, err := registry.OpenKey(src.hive, src.path, registry.READ|src.access)
		if err != nil {
			continue
		}
		names, _ := k.ReadValueNames(-1)
		for _, n := range names {
			if n == "" {
				continue
			}
			cmd, _, err := k.GetStringValue(n)
			if err != nil {
				continue
			}
			e := StartupEntry{ID: src.label + "|" + n, Name: n, Command: cmd, Source: src.label,
				Location: hiveName(src.hive) + `\` + src.path, Scope: src.scope, RequiresAdmin: src.scope == "machine"}
			e.approvedHive, e.approvedKey, e.valueName = hiveName(src.hive), src.approvedKey, n
			e.Enabled, _ = approvedState(src.hive, src.approvedKey, n)
			fillExe(&e)
			out = append(out, e)
		}
		k.Close()
	}
	dirs := GetSystemDirs()
	for _, f := range []struct{ dir, label, scope, hive string }{
		{dirs.StartupUser, "Startup folder (current user)", "user", "HKCU"},
		{dirs.StartupCommon, "Startup folder (all users)", "machine", "HKLM"},
	} {
		if f.dir == "" {
			continue
		}
		entries, _ := os.ReadDir(f.dir)
		for _, de := range entries {
			if de.IsDir() || strings.EqualFold(de.Name(), "desktop.ini") {
				continue
			}
			full := filepath.Join(f.dir, de.Name())
			e := StartupEntry{ID: f.label + "|" + de.Name(), Name: strings.TrimSuffix(de.Name(), filepath.Ext(de.Name())),
				Command: full, Exe: full, Source: f.label, Location: f.dir, Scope: f.scope, RequiresAdmin: f.scope == "machine"}
			e.approvedHive, e.approvedKey, e.valueName = f.hive, "StartupFolder", de.Name()
			hive := registry.CURRENT_USER
			if f.hive == "HKLM" {
				hive = registry.LOCAL_MACHINE
			}
			e.Enabled, _ = approvedState(hive, "StartupFolder", de.Name())
			if fi, err := os.Stat(full); err == nil {
				e.ExeExists, e.ExeSize = true, fi.Size()
			}
			out = append(out, e)
		}
	}
	return out
}

func fillExe(e *StartupEntry) {
	exe, _ := SplitCommand(e.Command)
	exe = expandEnv(exe)
	e.Exe = exe
	if fi, err := os.Stat(exe); err == nil {
		e.ExeExists, e.ExeSize = true, fi.Size()
		e.Publisher = FileVersion(exe).CompanyName
	}
}

// SetStartupEnabled toggles an entry the same way Task Manager does, by
// writing its StartupApproved flag. The entry itself is never deleted.
func SetStartupEnabled(id string, enabled bool) error {
	var target *StartupEntry
	for _, e := range StartupEntries() {
		if e.ID == id {
			e := e
			target = &e
			break
		}
	}
	if target == nil {
		return fmt.Errorf("startup entry not found (it may have been removed)")
	}
	hive := registry.CURRENT_USER
	if target.approvedHive == "HKLM" {
		hive = registry.LOCAL_MACHINE
	}
	k, _, err := registry.CreateKey(hive, approvedBase+target.approvedKey, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		if target.RequiresAdmin {
			return fmt.Errorf("changing all-users startup entries needs administrator rights; use Task Manager > Startup apps instead")
		}
		return err
	}
	defer k.Close()
	val := make([]byte, 12)
	if enabled {
		val[0] = 0x02
	} else {
		val[0] = 0x03
		var ft windows.Filetime = windows.NsecToFiletime(time.Now().UnixNano())
		binary.LittleEndian.PutUint32(val[4:], ft.LowDateTime)
		binary.LittleEndian.PutUint32(val[8:], ft.HighDateTime)
	}
	if err := k.SetBinaryValue(target.valueName, val); err != nil {
		if target.RequiresAdmin {
			return fmt.Errorf("changing all-users startup entries needs administrator rights; use Task Manager > Startup apps instead")
		}
		return err
	}
	return nil
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// SetRunAtLogin adds or removes a per-user Run entry (used for Jarvis itself).
func SetRunAtLogin(name, command string, enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if enabled {
		return k.SetStringValue(name, command)
	}
	if err := k.DeleteValue(name); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

// RunAtLoginEnabled reports whether the per-user Run entry exists.
func RunAtLoginEnabled(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(name)
	return err == nil
}
