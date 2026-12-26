//go:build !windows

package winx

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"jarvis/internal/config"
)

var startTime = time.Now()

// KnownFolders returns personal folders (XDG-style fallbacks for development).
func KnownFolders() config.Known {
	home, _ := os.UserHomeDir()
	if v := os.Getenv("JARVIS_FAKE_HOME"); v != "" {
		home = v
	}
	j := func(n string) string { return filepath.Join(home, n) }
	return config.Known{Home: home, Documents: j("Documents"), Downloads: j("Downloads"), Desktop: j("Desktop"),
		Music: j("Music"), Pictures: j("Pictures"), Videos: j("Videos")}
}

// GetSystemDirs returns development stand-ins for Windows system folders.
func GetSystemDirs() SystemDirs {
	k := KnownFolders()
	root := os.Getenv("JARVIS_FAKE_SYSROOT") // development: a fake C:\ layout
	if root == "" {
		return SystemDirs{SystemDrive: "/", SystemRoot: "/usr", ProgramFiles: "/opt", ProgramFilesX86: "/opt/x86",
			ProgramData: "/var/lib", UserProfile: k.Home, UsersRoot: filepath.Dir(k.Home),
			AppData: filepath.Join(k.Home, ".config"), LocalAppData: filepath.Join(k.Home, ".local", "share"), Temp: os.TempDir()}
	}
	j := func(p ...string) string { return filepath.Join(append([]string{root}, p...)...) }
	return SystemDirs{SystemDrive: root, SystemRoot: j("Windows"), ProgramFiles: j("Program Files"), ProgramFilesX86: j("Program Files (x86)"),
		ProgramData: j("ProgramData"), CommonFiles: j("Program Files", "Common Files"), CommonFilesX86: j("Program Files (x86)", "Common Files"),
		UserProfile: k.Home, UsersRoot: filepath.Dir(k.Home), AppData: filepath.Join(k.Home, "AppData", "Roaming"),
		LocalAppData: filepath.Join(k.Home, "AppData", "Local"), Temp: filepath.Join(k.Home, "AppData", "Local", "Temp"),
		StartMenuUser: filepath.Join(k.Home, "AppData", "Roaming", "Microsoft", "Windows", "Start Menu", "Programs")}
}

// Drives lists the root filesystem.
func Drives() []Drive {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return nil
	}
	return []Drive{{Root: "/", Label: "Root", FS: "linux", Type: "fixed", Ready: true, System: true,
		Total: st.Blocks * uint64(st.Bsize), Free: st.Bavail * uint64(st.Bsize)}}
}

// FileMetaOf reports attributes (hidden = dot-file on non-Windows).
func FileMetaOf(path string, withOwner bool) FileMeta {
	fi, err := os.Lstat(path)
	if err != nil {
		return FileMeta{}
	}
	return FileMeta{Exists: true, Hidden: strings.HasPrefix(fi.Name(), "."), Reparse: fi.Mode()&os.ModeSymlink != 0,
		ReadOnly: fi.Mode().Perm()&0o200 == 0}
}

// FileVersion is unavailable off Windows.
func FileVersion(path string) VersionInfo { return VersionInfo{} }

// RecycleFiles moves files to a development trash folder (Windows uses the Recycle Bin).
func RecycleFiles(paths []string) error {
	trash := filepath.Join(os.TempDir(), "jarvis-dev-trash", time.Now().Format("20060102-150405.000000"))
	if err := os.MkdirAll(trash, 0o755); err != nil {
		return err
	}
	for i, p := range paths {
		if err := os.Rename(p, filepath.Join(trash, filepath.Base(p)+"."+itoa(i))); err != nil {
			return err
		}
	}
	return nil
}

func itoa(i int) string { return strconv.Itoa(i) }

// CanRecycle reports whether a path's volume supports the Recycle Bin.
func CanRecycle(path string) bool { return true }

// RecycleBinInfo is unavailable off Windows.
func RecycleBinInfo() (RecycleInfo, error) { return RecycleInfo{}, ErrUnsupported }

// EmptyRecycleBin is unavailable off Windows.
func EmptyRecycleBin(root string) error { return ErrUnsupported }

// ShellOpen opens a file, folder or URL with the default handler.
func ShellOpen(target, args, dir string) error {
	if os.Getenv("JARVIS_NO_SHELL") != "" {
		return nil
	}
	cmd := "xdg-open"
	if runtime.GOOS == "darwin" {
		cmd = "open"
	}
	return exec.Command(cmd, target).Start()
}

// RevealInExplorer opens the containing folder.
func RevealInExplorer(path string) error { return ShellOpen(filepath.Dir(path), "", "") }

// RunElevatedCommand is unavailable off Windows.
func RunCommandLine(cmdline string) error { return ErrUnsupported }

// PickFolder is unavailable off Windows; the UI falls back to typed paths.
func PickFolder(owner uintptr, title, initial string) (string, error) { return "", ErrUnsupported }

// PickFiles is unavailable off Windows.
func PickFiles(owner uintptr, title string, multi bool, filters []Filter) ([]string, error) {
	return nil, ErrUnsupported
}

// SaveFile is unavailable off Windows.
func SaveFile(owner uintptr, title, defaultName string, filters []Filter) (string, error) {
	return "", ErrUnsupported
}

// UninstallEntries returns development sample data (JARVIS_FAKE_APPS) off Windows.
func UninstallEntries() []UninstallEntry {
	var out []UninstallEntry
	if p := os.Getenv("JARVIS_FAKE_APPS"); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			json.Unmarshal(b, &out)
		}
	}
	return out
}

// StoreApps returns nothing off Windows.
func StoreApps() ([]UninstallEntry, error) { return nil, nil }

// InstallerEvents returns nothing off Windows.
func InstallerEvents(max int) ([]InstallerEvent, error) { return nil, nil }

// StartupEntries returns development sample data (JARVIS_FAKE_STARTUP) off Windows.
func StartupEntries() []StartupEntry {
	var out []StartupEntry
	if p := os.Getenv("JARVIS_FAKE_STARTUP"); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			json.Unmarshal(b, &out)
		}
	}
	return out
}

// SetStartupEnabled is unavailable off Windows.
func SetStartupEnabled(id string, enabled bool) error { return ErrUnsupported }

// SetRunAtLogin is unavailable off Windows.
func SetRunAtLogin(name, command string, enabled bool) error { return nil }

// RunAtLoginEnabled is unavailable off Windows.
func RunAtLoginEnabled(name string) bool { return false }

// GetSystemInfo returns basic process-level information.
func GetSystemInfo() SystemInfo {
	h, _ := os.Hostname()
	return SystemInfo{ComputerName: h, OS: runtime.GOOS, UptimeSec: int64(time.Since(startTime).Seconds()), CPUCount: runtime.NumCPU()}
}

// IsAdmin reports whether the process is elevated.
func IsAdmin() bool { return os.Geteuid() == 0 }

// OpenSettingsPage is unavailable off Windows.
func OpenSettingsPage(uri string) error {
	return errors.New("Windows Settings is only available on Windows")
}

// SameVolume reports whether two paths are on the same filesystem.
func SameVolume(a, b string) bool {
	var sa, sb syscall.Stat_t
	if syscall.Stat(a, &sa) != nil || syscall.Stat(b, &sb) != nil {
		return false
	}
	return sa.Dev == sb.Dev
}

// VolumeRoot returns the mount root for a path (always "/" in development).
func VolumeRoot(path string) string { return "/" }

// FreeBytes returns free space available on the volume containing path.
func FreeBytes(path string) uint64 {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0
	}
	return st.Bavail * uint64(st.Bsize)
}

// SetHidden is a no-op off Windows.
func SetHidden(path string) {}

// MarkFromOtherDevice is a no-op off Windows.
func MarkFromOtherDevice(path string) {}

// Processes is unavailable off Windows.
func Processes() ([]ProcessInfo, error) { return nil, ErrUnsupported }

// EndProcess is unavailable off Windows.
func EndProcess(pid uint32, started int64) error { return ErrUnsupported }
