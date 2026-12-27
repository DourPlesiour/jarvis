package winx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"jarvis/internal/config"
)

// The Mac side of Jarvis uses only tools that come with macOS, so the app can
// be built on any computer without Apple's developer tools.

const loginLabel = "app.jarvis.pccontrol"

// run starts a macOS tool and returns what it prints.
func run(limit time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return string(out), errors.New(strings.TrimSpace(string(ee.Stderr)))
		}
	}
	return string(out), err
}

// script runs AppleScript. Values are passed as arguments, never pasted into
// the script text.
func script(limit time.Duration, src string, args ...string) (string, error) {
	out, err := run(limit, "/usr/bin/osascript", append([]string{"-e", src}, args...)...)
	if err != nil && strings.Contains(err.Error(), "-128") {
		return "", ErrCancelled
	}
	return strings.TrimRight(out, "\n"), err
}

// KnownFolders returns the personal folders.
func KnownFolders() config.Known {
	home, _ := os.UserHomeDir()
	j := func(n string) string { return filepath.Join(home, n) }
	return config.Known{Home: home, Documents: j("Documents"), Downloads: j("Downloads"), Desktop: j("Desktop"),
		Music: j("Music"), Pictures: j("Pictures"), Videos: j("Movies")}
}

// GetSystemDirs returns the macOS folders the Safety Guard knows about.
func GetSystemDirs() SystemDirs {
	home, _ := os.UserHomeDir()
	return MacDirs(home, os.TempDir())
}

// Drives lists the startup disk and mounted volumes.
func Drives() []Drive {
	var out []Drive
	add := func(root, label, kind string, system bool) {
		var st syscall.Statfs_t
		if syscall.Statfs(root, &st) != nil || st.Blocks == 0 {
			return
		}
		fs := make([]byte, 0, len(st.Fstypename))
		for _, c := range st.Fstypename {
			if c == 0 {
				break
			}
			fs = append(fs, byte(c))
		}
		if n := string(fs); n == "smbfs" || n == "nfs" || n == "afpfs" || n == "webdav" {
			kind = "network"
		}
		out = append(out, Drive{Root: root, Label: label, FS: strings.ToUpper(string(fs)), Type: kind, Ready: true, System: system,
			Total: st.Blocks * uint64(st.Bsize), Free: st.Bavail * uint64(st.Bsize)})
	}
	main := "Macintosh HD"
	var more []string
	ents, _ := os.ReadDir("/Volumes")
	for _, e := range ents {
		p := filepath.Join("/Volumes", e.Name())
		if t, err := os.Readlink(p); err == nil {
			if t == "/" {
				main = e.Name()
			}
			continue
		}
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !SameVolume(p, "/") {
			more = append(more, p)
		}
	}
	add("/", main, "fixed", true)
	for _, p := range more {
		add(p, filepath.Base(p), "removable", false)
	}
	return out
}

// RecycleFiles moves files to the Trash.
func RecycleFiles(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			return fmt.Errorf("not a full path: %s", p)
		}
	}
	if _, err := os.Stat("/usr/bin/trash"); err == nil { // macOS 15 and newer
		if _, err := run(2*time.Minute, "/usr/bin/trash", paths...); err == nil {
			return nil
		}
		// fall through with whatever is still there
	}
	for _, p := range paths {
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		if _, err := script(2*time.Minute, "on run argv\ntell application \"Finder\" to delete (POSIX file (item 1 of argv) as alias)\nend run", p); err != nil {
			return fmt.Errorf("couldn't move %s to the Trash. If macOS asked, allow Jarvis to control Finder (System Settings, Privacy & Security, Automation): %w", filepath.Base(p), err)
		}
	}
	return nil
}

// CanRecycle reports whether a path's volume has a Trash.
func CanRecycle(path string) bool { return true }

// RecycleBinInfo counts what is in the Trash. macOS may refuse to show it.
func RecycleBinInfo() (RecycleInfo, error) {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".Trash")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return RecycleInfo{}, ErrUnsupported
	}
	var r RecycleInfo
	for _, e := range ents {
		if e.Name() == ".DS_Store" {
			continue
		}
		r.Items++
		filepath.WalkDir(filepath.Join(dir, e.Name()), func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if fi, err := d.Info(); err == nil {
					r.Bytes += fi.Size()
				}
			}
			return nil
		})
	}
	r.Drives = []RecycleDrive{{Root: "/", Label: "Trash", Items: r.Items, Bytes: r.Bytes}}
	return r, nil
}

// EmptyRecycleBin empties the Trash through Finder.
func EmptyRecycleBin(root string) error {
	_, err := script(10*time.Minute, `tell application "Finder" to empty the trash`)
	return err
}

// ShellOpen opens a file, folder, app or link. args are for apps; a quoted
// file as the first argument is opened with that app.
func ShellOpen(target, args, dir string) error {
	if os.Getenv("JARVIS_NO_SHELL") != "" {
		return nil
	}
	if strings.HasPrefix(target, "-") {
		return errors.New("can't open " + target)
	}
	cl := OpenArgs(target, args, func(p string) bool { _, err := os.Stat(p); return err == nil })
	_, err := run(20*time.Second, "/usr/bin/open", cl...)
	return err
}

// RevealInExplorer shows a file in Finder.
func RevealInExplorer(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("can't show " + path)
	}
	if fi, err := os.Stat(path); err == nil && fi.IsDir() && !strings.HasSuffix(strings.ToLower(path), ".app") {
		return ShellOpen(path, "", "")
	}
	_, err := run(20*time.Second, "/usr/bin/open", "-R", path)
	return err
}

// RunCommandLine isn't used on a Mac: apps are removed in Finder.
func RunCommandLine(cmdline string) error { return ErrUnsupported }

const pickWait = 30 * time.Minute

// PickFolder shows the Mac folder picker.
func PickFolder(owner uintptr, title, initial string) (string, error) {
	if title == "" {
		title = "Choose a folder"
	}
	if fi, err := os.Stat(initial); err != nil || !fi.IsDir() {
		initial, _ = os.UserHomeDir()
	}
	out, err := script(pickWait, `on run argv
activate
return POSIX path of (choose folder with prompt (item 1 of argv) default location (POSIX file (item 2 of argv) as alias))
end run`, title, initial)
	if err != nil {
		return "", err
	}
	if len(out) > 1 {
		out = strings.TrimRight(out, "/")
	}
	return out, nil
}

// PickFiles shows the Mac file picker.
func PickFiles(owner uintptr, title string, multi bool, filters []Filter) ([]string, error) {
	if title == "" {
		title = "Choose a file"
	}
	src := `on run argv
activate
set t to {}
repeat with i from 3 to (count argv)
set end of t to item i of argv
end repeat
set m to ((item 2 of argv) is "1")
if (count t) is 0 then
set r to choose file with prompt (item 1 of argv) multiple selections allowed m
else
set r to choose file with prompt (item 1 of argv) of type t multiple selections allowed m
end if
if class of r is not list then set r to {r}
set o to ""
repeat with f in r
set o to o & POSIX path of f & linefeed
end repeat
return o
end run`
	many := "0"
	if multi {
		many = "1"
	}
	out, err := script(pickWait, src, append([]string{title, many}, FilterExts(filters)...)...)
	if err != nil {
		return nil, err
	}
	var list []string
	for _, p := range strings.Split(out, "\n") {
		if p != "" {
			list = append(list, p)
		}
	}
	if len(list) == 0 {
		return nil, ErrCancelled
	}
	return list, nil
}

// SaveFile asks where to save a file.
func SaveFile(owner uintptr, title, defaultName string, filters []Filter) (string, error) {
	out, err := script(pickWait, `on run argv
activate
return POSIX path of (choose file name with prompt (item 1 of argv) default name (item 2 of argv))
end run`, title, defaultName)
	if err != nil {
		return "", err
	}
	if ex := FilterExts(filters); len(ex) > 0 && filepath.Ext(out) == "" {
		out += "." + ex[0]
	}
	return out, nil
}

// AppFolders returns the apps in the usual places, one level of folders deep.
func AppFolders() []string {
	home, _ := os.UserHomeDir()
	var out []string
	for _, root := range []string{"/Applications", "/System/Applications", filepath.Join(home, "Applications")} {
		ents, _ := os.ReadDir(root)
		for _, e := range ents {
			p := filepath.Join(root, e.Name())
			if strings.HasSuffix(e.Name(), ".app") {
				out = append(out, p)
			} else if e.IsDir() {
				sub, _ := os.ReadDir(p)
				for _, s := range sub {
					if strings.HasSuffix(s.Name(), ".app") {
						out = append(out, filepath.Join(p, s.Name()))
					}
				}
			}
		}
	}
	return out
}

// UninstallEntries lists the apps you installed, with their versions.
func UninstallEntries() []UninstallEntry {
	var apps []string
	for _, p := range AppFolders() {
		if !strings.HasPrefix(p, "/System/") {
			apps = append(apps, p)
		}
	}
	out := make([]UninstallEntry, len(apps))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, p := range apps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			e := UninstallEntry{Key: p, Name: strings.TrimSuffix(filepath.Base(p), ".app"), InstallLocation: p, Source: "Applications"}
			if doc, err := run(5*time.Second, "/usr/bin/plutil", "-convert", "xml1", "-o", "-", filepath.Join(p, "Contents", "Info.plist")); err == nil {
				e.Version = plistValue(doc, "CFBundleShortVersionString")
				if id := plistValue(doc, "CFBundleIdentifier"); id != "" {
					e.Key = id
					if parts := strings.Split(id, "."); len(parts) > 2 {
						e.Publisher = parts[1]
					}
				}
			}
			if fi, err := os.Stat(p); err == nil {
				e.InstallDate = fi.ModTime().Format("2006-01-02")
			}
			out[i] = e
		}()
	}
	wg.Wait()
	sort.Slice(out, func(a, b int) bool { return out[a].Key < out[b].Key })
	return out
}

// StartupEntries isn't shown on a Mac: macOS lists login items itself.
func StartupEntries() []StartupEntry { return nil }

func loginFile() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", loginLabel+".plist")
}

// SetRunAtLogin starts Jarvis when you sign in, or stops doing so.
func SetRunAtLogin(name, command string, enabled bool) error {
	f := loginFile()
	if !enabled {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	exe, args := SplitCommand(command)
	if strings.Contains(exe, "/AppTranslocation/") {
		return errors.New("move Jarvis to the Applications folder first, open it from there, then try again")
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	return os.WriteFile(f, []byte(loginPlist(loginLabel, append([]string{exe}, strings.Fields(args)...))), 0o644)
}

// RunAtLoginEnabled reports whether Jarvis starts when you sign in.
func RunAtLoginEnabled(name string) bool { _, err := os.Stat(loginFile()); return err == nil }

var (
	infoMu   sync.Mutex
	infoAt   time.Time
	info     SystemInfo
	bootedAt time.Time
)

// GetSystemInfo reads memory, processor use and uptime (at most every 2 seconds).
func GetSystemInfo() SystemInfo {
	infoMu.Lock()
	defer infoMu.Unlock()
	if info.OS == "" {
		info.CPUCount = runtime.NumCPU()
		info.ComputerName, _ = os.Hostname()
		if n, err := run(5*time.Second, "/usr/sbin/scutil", "--get", "ComputerName"); err == nil && strings.TrimSpace(n) != "" {
			info.ComputerName = strings.TrimSpace(n)
		}
		info.OS = "macOS"
		if v, err := run(5*time.Second, "/usr/bin/sw_vers", "-productVersion"); err == nil {
			info.OS = "macOS " + strings.TrimSpace(v)
		}
		if v, err := run(5*time.Second, "/usr/sbin/sysctl", "-n", "hw.memsize"); err == nil {
			info.MemTotal, _ = strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		}
		if v, err := run(5*time.Second, "/usr/sbin/sysctl", "-n", "kern.boottime"); err == nil {
			bootedAt = parseBootTime(v)
		}
	}
	if time.Since(infoAt) < 2*time.Second {
		return info
	}
	infoAt = time.Now()
	if !bootedAt.IsZero() {
		info.UptimeSec = int64(time.Since(bootedAt).Seconds())
	}
	if v, err := run(5*time.Second, "/usr/bin/vm_stat"); err == nil {
		info.MemAvail = min(parseVMStat(v), info.MemTotal)
		if info.MemTotal > 0 {
			info.MemLoad = uint32((info.MemTotal - info.MemAvail) * 100 / info.MemTotal)
		}
	}
	if v, err := run(5*time.Second, "/bin/ps", "-A", "-o", "%cpu="); err == nil {
		sum := 0.0
		for _, x := range strings.Fields(v) {
			f, _ := strconv.ParseFloat(x, 64)
			sum += f
		}
		info.CPUPercent = min(100, sum/float64(max(1, info.CPUCount)))
	}
	return info
}

// OpenSettingsPage opens System Settings.
func OpenSettingsPage(uri string) error {
	_, err := run(20*time.Second, "/usr/bin/open", "-b", "com.apple.systempreferences")
	return err
}

// Processes lists the running programs.
func Processes() ([]ProcessInfo, error) {
	out, err := run(10*time.Second, "/bin/ps", "-axww", "-o", "pid=,rss=,time=,lstart=,comm=")
	if err != nil && out == "" {
		return nil, err
	}
	return parsePS(out), nil
}

// EndProcess asks a program to stop, after checking that it is still the same one.
func EndProcess(pid uint32, started int64) error {
	list, err := Processes()
	if err != nil {
		return err
	}
	for _, p := range list {
		if p.PID == pid && p.Started == started {
			if pid <= 1 {
				return errors.New("this is part of macOS")
			}
			return syscall.Kill(int(pid), syscall.SIGTERM)
		}
	}
	return errors.New("that program isn't running any more")
}

// Notify shows a macOS notification.
func Notify(title, text string) error {
	_, err := script(20*time.Second, "on run argv\ndisplay notification (item 2 of argv) with title (item 1 of argv)\nend run", title, text)
	return err
}

// Alert shows a message with one button.
func Alert(title, text string) {
	script(pickWait, "on run argv\nactivate\ndisplay alert (item 1 of argv) message (item 2 of argv)\nend run", title, text)
}
