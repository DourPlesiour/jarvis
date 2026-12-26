//go:build windows

package winx

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"jarvis/internal/config"
)

var (
	modShell32  = windows.NewLazySystemDLL("shell32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modShlwapi  = windows.NewLazySystemDLL("shlwapi.dll")

	procSHFileOperationW   = modShell32.NewProc("SHFileOperationW")
	procSHQueryRecycleBinW = modShell32.NewProc("SHQueryRecycleBinW")
	procSHEmptyRecycleBinW = modShell32.NewProc("SHEmptyRecycleBinW")
	procGlobalMemoryStatus = modKernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemTimes     = modKernel32.NewProc("GetSystemTimes")
	procGetTickCount64     = modKernel32.NewProc("GetTickCount64")
	procGetVolumePathNameW = modKernel32.NewProc("GetVolumePathNameW")
	procPathIsNetworkPathW = modShlwapi.NewProc("PathIsNetworkPathW")
)

func knownFolder(id *windows.KNOWNFOLDERID) string {
	p, err := windows.KnownFolderPath(id, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return ""
	}
	return p
}

// KnownFolders resolves the user's personal folders through the Windows Known
// Folder API, so redirected (e.g. OneDrive) Documents/Desktop are honoured.
func KnownFolders() config.Known {
	return config.Known{
		Home:      knownFolder(windows.FOLDERID_Profile),
		Documents: knownFolder(windows.FOLDERID_Documents),
		Downloads: knownFolder(windows.FOLDERID_Downloads),
		Desktop:   knownFolder(windows.FOLDERID_Desktop),
		Music:     knownFolder(windows.FOLDERID_Music),
		Pictures:  knownFolder(windows.FOLDERID_Pictures),
		Videos:    knownFolder(windows.FOLDERID_Videos),
	}
}

// GetSystemDirs resolves Windows system locations through Known Folder IDs
// (with environment fallbacks).
func GetSystemDirs() SystemDirs {
	env := func(k string) string { return os.Getenv(k) }
	or := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	d := SystemDirs{
		SystemRoot:      or(knownFolder(windows.FOLDERID_Windows), env("SystemRoot")),
		ProgramFiles:    or(knownFolder(windows.FOLDERID_ProgramFiles), env("ProgramFiles")),
		ProgramFilesX86: or(knownFolder(windows.FOLDERID_ProgramFilesX86), env("ProgramFiles(x86)")),
		ProgramData:     or(knownFolder(windows.FOLDERID_ProgramData), env("ProgramData")),
		CommonFiles:     or(knownFolder(windows.FOLDERID_ProgramFilesCommon), env("CommonProgramFiles")),
		CommonFilesX86:  or(knownFolder(windows.FOLDERID_ProgramFilesCommonX86), env("CommonProgramFiles(x86)")),
		UserProfile:     or(knownFolder(windows.FOLDERID_Profile), env("USERPROFILE")),
		UsersRoot:       knownFolder(windows.FOLDERID_UserProfiles),
		AppData:         or(knownFolder(windows.FOLDERID_RoamingAppData), env("APPDATA")),
		LocalAppData:    or(knownFolder(windows.FOLDERID_LocalAppData), env("LOCALAPPDATA")),
		Temp:            os.TempDir(),
		PublicDir:       knownFolder(windows.FOLDERID_Public),
		OneDrive:        env("OneDrive"),
		StartMenuUser:   knownFolder(windows.FOLDERID_Programs),
		StartMenuCommon: knownFolder(windows.FOLDERID_CommonPrograms),
		StartupUser:     knownFolder(windows.FOLDERID_Startup),
		StartupCommon:   knownFolder(windows.FOLDERID_CommonStartup),
	}
	d.SystemDrive = or(env("SystemDrive"), filepath.VolumeName(d.SystemRoot))
	if d.UsersRoot == "" && d.UserProfile != "" {
		d.UsersRoot = filepath.Dir(d.UserProfile)
	}
	return d
}

// Drives enumerates logical drives with capacity and type.
func Drives() []Drive {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	sysDrive := strings.ToUpper(os.Getenv("SystemDrive"))
	out := []Drive{}
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		r16, _ := windows.UTF16PtrFromString(root)
		d := Drive{Root: root, System: strings.HasPrefix(strings.ToUpper(root), sysDrive) && sysDrive != ""}
		switch windows.GetDriveType(r16) {
		case windows.DRIVE_FIXED:
			d.Type = "fixed"
		case windows.DRIVE_REMOVABLE:
			d.Type = "removable"
		case windows.DRIVE_REMOTE:
			d.Type = "network"
		case windows.DRIVE_CDROM:
			d.Type = "cdrom"
		case windows.DRIVE_RAMDISK:
			d.Type = "ram"
		default:
			d.Type = "unknown"
		}
		if d.Type == "cdrom" || d.Type == "unknown" {
			out = append(out, d)
			continue
		}
		var free, total, totalFree uint64
		if windows.GetDiskFreeSpaceEx(r16, &free, &total, &totalFree) == nil {
			d.Ready, d.Total, d.Free = true, total, free
		}
		label := make([]uint16, 261)
		fs := make([]uint16, 261)
		if windows.GetVolumeInformation(r16, &label[0], uint32(len(label)), nil, nil, nil, &fs[0], uint32(len(fs))) == nil {
			d.Label = windows.UTF16ToString(label)
			d.FS = windows.UTF16ToString(fs)
		}
		out = append(out, d)
	}
	return out
}

// FileMetaOf reads attributes without following reparse points, and optionally
// the owner SID (TrustedInstaller ownership marks protected Windows files).
func FileMetaOf(path string, withOwner bool) FileMeta {
	p16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return FileMeta{}
	}
	attrs, err := windows.GetFileAttributes(p16)
	if err != nil {
		return FileMeta{}
	}
	m := FileMeta{
		Exists:   true,
		Hidden:   attrs&windows.FILE_ATTRIBUTE_HIDDEN != 0,
		System:   attrs&windows.FILE_ATTRIBUTE_SYSTEM != 0,
		Reparse:  attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0,
		ReadOnly: attrs&windows.FILE_ATTRIBUTE_READONLY != 0,
	}
	if withOwner {
		if sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION); err == nil {
			if sid, _, err := sd.Owner(); err == nil && sid != nil {
				m.OwnerSID = sid.String()
				m.OwnedByTrustedInstall = m.OwnerSID == SIDTrustedInstaller
				m.OwnedBySystem = m.OwnerSID == SIDLocalSystem
			}
		}
	}
	return m
}

// FileVersion reads the VERSIONINFO resource of a binary.
func FileVersion(path string) VersionInfo {
	var vi VersionInfo
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 || size > 4<<20 {
		return vi
	}
	buf := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])) != nil {
		return vi
	}
	var fixed *windows.VS_FIXEDFILEINFO
	var flen uint32
	if windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&fixed), &flen) == nil && fixed != nil && flen > 0 {
		vi.FileVersion = fmt.Sprintf("%d.%d.%d.%d", fixed.FileVersionMS>>16, fixed.FileVersionMS&0xffff, fixed.FileVersionLS>>16, fixed.FileVersionLS&0xffff)
		vi.ProductVersion = fmt.Sprintf("%d.%d.%d.%d", fixed.ProductVersionMS>>16, fixed.ProductVersionMS&0xffff, fixed.ProductVersionLS>>16, fixed.ProductVersionLS&0xffff)
	}
	type langCP struct{ Lang, CP uint16 }
	var trans *langCP
	var tlen uint32
	prefixes := []string{}
	if windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&trans), &tlen) == nil && trans != nil && tlen >= 4 {
		prefixes = append(prefixes, fmt.Sprintf(`\StringFileInfo\%04x%04x\`, trans.Lang, trans.CP))
	}
	prefixes = append(prefixes, `\StringFileInfo\040904b0\`, `\StringFileInfo\040904e4\`, `\StringFileInfo\000004b0\`)
	str := func(name string) string {
		for _, pre := range prefixes {
			var p *uint16
			var l uint32
			if windows.VerQueryValue(unsafe.Pointer(&buf[0]), pre+name, unsafe.Pointer(&p), &l) == nil && p != nil && l > 0 {
				s := windows.UTF16ToString(unsafe.Slice(p, l))
				if strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
		return ""
	}
	vi.ProductName = str("ProductName")
	vi.CompanyName = str("CompanyName")
	vi.Description = str("FileDescription")
	if s := str("FileVersion"); s != "" {
		vi.FileVersion = s
	}
	if s := str("ProductVersion"); s != "" {
		vi.ProductVersion = s
	}
	return vi
}

type shFileOpStruct struct {
	Hwnd                 uintptr
	Func                 uint32
	From                 *uint16
	To                   *uint16
	Flags                uint16
	AnyOperationsAborted int32
	NameMappings         uintptr
	ProgressTitle        *uint16
}

const (
	foDelete           = 0x0003
	fofSilent          = 0x0004
	fofNoConfirmation  = 0x0010
	fofAllowUndo       = 0x0040
	fofNoErrorUI       = 0x0400
	fofWantNukeWarning = 0x4000
)

// VolumeRoot returns the volume mount point containing path, e.g. `D:\`.
func VolumeRoot(path string) string {
	p16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return filepath.VolumeName(path) + `\`
	}
	buf := make([]uint16, 1024)
	r, _, _ := procGetVolumePathNameW.Call(uintptr(unsafe.Pointer(p16)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r == 0 {
		return filepath.VolumeName(path) + `\`
	}
	return windows.UTF16ToString(buf)
}

// SameVolume reports whether two paths share a volume (so a move is a rename).
func SameVolume(a, b string) bool {
	return strings.EqualFold(VolumeRoot(a), VolumeRoot(b))
}

// CanRecycle reports whether the path is on a local fixed drive, where Windows
// keeps a Recycle Bin. Removable and network drives delete permanently, so
// Jarvis refuses to "recycle" there and offers quarantine instead.
func CanRecycle(path string) bool {
	p16, _ := windows.UTF16PtrFromString(path)
	if r, _, _ := procPathIsNetworkPathW.Call(uintptr(unsafe.Pointer(p16))); r != 0 {
		return false
	}
	root := VolumeRoot(path)
	r16, _ := windows.UTF16PtrFromString(root)
	return windows.GetDriveType(r16) == windows.DRIVE_FIXED
}

// RecycleFiles sends each path to the Recycle Bin. FOF_WANTNUKEWARNING makes
// Windows ask before permanently deleting anything that cannot be recycled.
func RecycleFiles(paths []string) error {
	for _, p := range paths {
		if !CanRecycle(p) {
			return fmt.Errorf("%s is not on a local drive with a Recycle Bin", p)
		}
		from, err := windows.UTF16FromString(p)
		if err != nil {
			return err
		}
		from = append(from, 0) // double-null terminated list
		op := shFileOpStruct{Func: foDelete, From: &from[0],
			Flags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI | fofWantNukeWarning}
		r, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
		runtime.KeepAlive(from)
		if r != 0 {
			return fmt.Errorf("Windows could not move %s to the Recycle Bin (code 0x%x)", p, r)
		}
		if op.AnyOperationsAborted != 0 {
			return fmt.Errorf("moving %s to the Recycle Bin was cancelled", p)
		}
		if _, err := os.Lstat(p); err == nil {
			return fmt.Errorf("%s is still present after recycling (it may be in use)", p)
		}
	}
	return nil
}

type shQueryRBInfo struct {
	CbSize   uint32
	Size     int64
	NumItems int64
}

func queryRecycleBin(root string) (items, bytes int64, err error) {
	info := shQueryRBInfo{CbSize: uint32(unsafe.Sizeof(shQueryRBInfo{}))}
	var r16 *uint16
	if root != "" {
		if r16, err = windows.UTF16PtrFromString(root); err != nil {
			return 0, 0, err
		}
	}
	r, _, _ := procSHQueryRecycleBinW.Call(uintptr(unsafe.Pointer(r16)), uintptr(unsafe.Pointer(&info)))
	if r != 0 {
		return 0, 0, fmt.Errorf("SHQueryRecycleBin failed (0x%x)", r)
	}
	return info.NumItems, info.Size, nil
}

// RecycleBinInfo returns the size and item count of every drive's Recycle Bin.
func RecycleBinInfo() (RecycleInfo, error) {
	out := RecycleInfo{Drives: []RecycleDrive{}}
	items, bytes, err := queryRecycleBin("")
	if err != nil {
		return out, err
	}
	out.Items, out.Bytes = items, bytes
	for _, d := range Drives() {
		if !d.Ready || d.Type != "fixed" {
			continue
		}
		if n, b, err := queryRecycleBin(d.Root); err == nil {
			out.Drives = append(out.Drives, RecycleDrive{Root: d.Root, Label: d.Label, Items: n, Bytes: b})
		}
	}
	return out, nil
}

// EmptyRecycleBin permanently empties one drive's Recycle Bin (root such as
// `D:\`), or every drive's when root is empty. Jarvis only calls this after
// the user has confirmed in its own dialog.
func EmptyRecycleBin(root string) error {
	var r16 *uint16
	if root != "" {
		var err error
		if r16, err = windows.UTF16PtrFromString(root); err != nil {
			return err
		}
	}
	r, _, _ := procSHEmptyRecycleBinW.Call(0, uintptr(unsafe.Pointer(r16)), 0x1|0x2|0x4)
	if r != 0 && r != 0x8000FFFF { // E_UNEXPECTED is returned when already empty
		return fmt.Errorf("Windows could not empty the Recycle Bin (0x%x)", r)
	}
	return nil
}

// ShellOpen opens a file, folder, program or URL via ShellExecute.
func ShellOpen(target, args, dir string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	t16, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	var a16, d16 *uint16
	if args != "" {
		a16, _ = windows.UTF16PtrFromString(args)
	}
	if dir != "" {
		d16, _ = windows.UTF16PtrFromString(dir)
	}
	return windows.ShellExecute(0, verb, t16, a16, d16, windows.SW_SHOWNORMAL)
}

// RevealInExplorer opens File Explorer with the item selected.
func RevealInExplorer(path string) error {
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		return ShellOpen(path, "", "")
	}
	return ShellOpen("explorer.exe", `/select,"`+path+`"`, "")
}

// OpenSettingsPage opens a Windows Settings URI such as ms-settings:appsfeatures.
func OpenSettingsPage(uri string) error { return ShellOpen(uri, "", "") }

// RunCommandLine launches a registered command line (e.g. an official
// uninstaller) through ShellExecute so Windows can show its UAC prompt.
func RunCommandLine(cmdline string) error {
	exe, args := SplitCommand(cmdline)
	if exe == "" {
		return fmt.Errorf("empty command")
	}
	exe = expandEnv(exe)
	return ShellOpen(exe, args, "")
}

// expandEnv expands %VAR% references using the Windows API.
func expandEnv(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	if v, err := registry.ExpandString(s); err == nil {
		return v
	}
	return s
}

// hiddenCmd builds a console command that runs without flashing a window.
func hiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var (
	cpuMu                         sync.Mutex
	lastIdle, lastKernel, lastUsr uint64
)

func fileTimeU64(ft windows.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

// GetSystemInfo returns memory, CPU usage (since the previous call), uptime and OS details.
func GetSystemInfo() SystemInfo {
	si := SystemInfo{CPUCount: runtime.NumCPU()}
	si.ComputerName, _ = windows.ComputerName()
	v := windows.RtlGetVersion()
	edition := "Windows"
	if v.BuildNumber >= 22000 {
		edition = "Windows 11"
	} else if v.MajorVersion == 10 {
		edition = "Windows 10"
	}
	si.OS = fmt.Sprintf("%s (build %d)", edition, v.BuildNumber)
	ms := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	if r, _, _ := procGlobalMemoryStatus.Call(uintptr(unsafe.Pointer(&ms))); r != 0 {
		si.MemTotal, si.MemAvail, si.MemLoad = ms.TotalPhys, ms.AvailPhys, ms.MemoryLoad
	}
	if r, _, _ := procGetTickCount64.Call(); r != 0 {
		si.UptimeSec = int64(r / 1000)
	}
	var idle, kern, usr windows.Filetime
	if r, _, _ := procGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kern)), uintptr(unsafe.Pointer(&usr))); r != 0 {
		i, k, u := fileTimeU64(idle), fileTimeU64(kern), fileTimeU64(usr)
		cpuMu.Lock()
		if lastKernel != 0 {
			di, dk, du := i-lastIdle, k-lastKernel, u-lastUsr
			if total := dk + du; total > 0 {
				si.CPUPercent = float64(total-di) * 100 / float64(total)
			}
		}
		lastIdle, lastKernel, lastUsr = i, k, u
		cpuMu.Unlock()
	}
	return si
}

// IsAdmin reports whether the current process token is elevated.
func IsAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// ensure time is referenced for builds that trim GetSystemInfo
var _ = time.Second

// FreeBytes returns free space available to the user on the volume containing path.
func FreeBytes(path string) uint64 {
	p16, err := windows.UTF16PtrFromString(VolumeRoot(path))
	if err != nil {
		return 0
	}
	var free, total, totalFree uint64
	if windows.GetDiskFreeSpaceEx(p16, &free, &total, &totalFree) != nil {
		return 0
	}
	return free
}

// SetHidden marks a folder hidden (used for Jarvis's partial-upload folders).
func SetHidden(path string) {
	p16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	if attrs, err := windows.GetFileAttributes(p16); err == nil {
		windows.SetFileAttributes(p16, attrs|windows.FILE_ATTRIBUTE_HIDDEN)
	}
}

// MarkFromOtherDevice adds the Windows "mark of the web" to a received file so
// SmartScreen and Office Protected View treat it like a download from
// another device. Jarvis never runs received files itself.
func MarkFromOtherDevice(path string) {
	_ = os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\nHostUrl=about:jarvis-wireless-transfer\r\n"), 0o644)
}
