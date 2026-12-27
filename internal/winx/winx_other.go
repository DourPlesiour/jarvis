//go:build !windows

package winx

import (
	"os"
	"strings"
	"syscall"
)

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

// StoreApps returns nothing off Windows.
func StoreApps() ([]UninstallEntry, error) { return nil, nil }

// InstallerEvents returns nothing off Windows.
func InstallerEvents(max int) ([]InstallerEvent, error) { return nil, nil }

// SetStartupEnabled is unavailable off Windows.
func SetStartupEnabled(id string, enabled bool) error { return ErrUnsupported }

// IsAdmin reports whether the process is elevated.
func IsAdmin() bool { return os.Geteuid() == 0 }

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
