// Package winx wraps the Windows APIs Jarvis needs (known folders, drives,
// Recycle Bin, registry, shell, native dialogs, system information). Every
// function has a non-Windows fallback so the core logic can be developed and
// tested on any OS; only the Windows implementations ship in the product.
package winx

import (
	"errors"
	"strings"
	"time"
)

// ErrUnsupported is returned by features that only exist on Windows.
var ErrUnsupported = errors.New("this feature is only available on Windows")

// ErrCancelled is returned when the user closes a dialog without choosing.
var ErrCancelled = errors.New("cancelled")

// SystemDirs are the Windows locations used by the Safety Guard.
type SystemDirs struct {
	Mac             bool   `json:"mac,omitempty"`
	SystemDrive     string `json:"systemDrive"`
	SystemRoot      string `json:"systemRoot"`
	ProgramFiles    string `json:"programFiles"`
	ProgramFilesX86 string `json:"programFilesX86"`
	ProgramData     string `json:"programData"`
	CommonFiles     string `json:"commonFiles"`
	CommonFilesX86  string `json:"commonFilesX86"`
	UserProfile     string `json:"userProfile"`
	UsersRoot       string `json:"usersRoot"`
	AppData         string `json:"appData"`
	LocalAppData    string `json:"localAppData"`
	Temp            string `json:"temp"`
	PublicDir       string `json:"public"`
	OneDrive        string `json:"oneDrive"`
	StartMenuUser   string `json:"startMenuUser"`
	StartMenuCommon string `json:"startMenuCommon"`
	StartupUser     string `json:"startupUser"`
	StartupCommon   string `json:"startupCommon"`
}

// Drive describes a mounted volume.
type Drive struct {
	Root   string `json:"root"`
	Label  string `json:"label"`
	FS     string `json:"fs"`
	Type   string `json:"type"` // fixed | removable | network | cdrom | ram | unknown
	Total  uint64 `json:"total"`
	Free   uint64 `json:"free"`
	Ready  bool   `json:"ready"`
	System bool   `json:"system"`
}

// FileMeta holds attributes the Safety Guard checks beyond the path.
type FileMeta struct {
	Exists                bool   `json:"exists"`
	Hidden                bool   `json:"hidden"`
	System                bool   `json:"system"`
	Reparse               bool   `json:"reparse"`
	ReadOnly              bool   `json:"readOnly"`
	OwnerSID              string `json:"ownerSid"`
	OwnedByTrustedInstall bool   `json:"ownedByTrustedInstaller"`
	OwnedBySystem         bool   `json:"ownedBySystem"`
}

// Well-known owner SIDs.
const (
	SIDTrustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
	SIDLocalSystem      = "S-1-5-18"
)

// VersionInfo is the VERSIONINFO resource of an executable or plug-in binary.
type VersionInfo struct {
	FileVersion    string `json:"fileVersion"`
	ProductVersion string `json:"productVersion"`
	ProductName    string `json:"productName"`
	CompanyName    string `json:"companyName"`
	Description    string `json:"description"`
}

// UninstallEntry is one program registered in Windows "Installed apps".
type UninstallEntry struct {
	Key             string `json:"key"`
	Name            string `json:"name"`
	Version         string `json:"version"`
	Publisher       string `json:"publisher"`
	InstallLocation string `json:"installLocation"`
	InstallDate     string `json:"installDate"` // YYYY-MM-DD when known
	UninstallString string `json:"uninstallString"`
	DisplayIcon     string `json:"displayIcon"`
	EstimatedSizeKB uint64 `json:"estimatedSizeKb"`
	Source          string `json:"source"`
}

// InstallerEvent is a Windows Installer (MSI) install/removal record from the event log.
type InstallerEvent struct {
	RecordID  string    `json:"recordId"`
	EventID   int       `json:"eventId"`
	Time      time.Time `json:"time"`
	Product   string    `json:"product"`
	Version   string    `json:"version"`
	Publisher string    `json:"publisher"`
	Removal   bool      `json:"removal"`
}

// StartupEntry is a program configured to start when the user signs in.
type StartupEntry struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Command       string `json:"command"`
	Exe           string `json:"exe"`
	Source        string `json:"source"`
	Location      string `json:"location"`
	Scope         string `json:"scope"` // user | machine
	Enabled       bool   `json:"enabled"`
	RequiresAdmin bool   `json:"requiresAdmin"`
	Publisher     string `json:"publisher"`
	ExeExists     bool   `json:"exeExists"`
	ExeSize       int64  `json:"exeSize"`
	approvedKey   string
	approvedHive  string
	valueName     string
}

// RecycleInfo summarises the Recycle Bin.
type RecycleInfo struct {
	Items  int64          `json:"items"`
	Bytes  int64          `json:"bytes"`
	Drives []RecycleDrive `json:"drives"`
}

// RecycleDrive is one drive's own Recycle Bin.
type RecycleDrive struct {
	Root  string `json:"root"`
	Label string `json:"label"`
	Items int64  `json:"items"`
	Bytes int64  `json:"bytes"`
}

// SystemInfo is a snapshot for the dashboard's PC health panel.
type SystemInfo struct {
	ComputerName string  `json:"computerName"`
	OS           string  `json:"os"`
	UptimeSec    int64   `json:"uptimeSec"`
	MemTotal     uint64  `json:"memTotal"`
	MemAvail     uint64  `json:"memAvail"`
	MemLoad      uint32  `json:"memLoad"`
	CPUPercent   float64 `json:"cpuPercent"`
	CPUCount     int     `json:"cpuCount"`
}

// Filter is a file-type filter for native dialogs, e.g. {"CSV files", "*.csv"}.
type Filter struct {
	Name    string
	Pattern string
}

// SplitCommand separates an executable path from its arguments in a Windows
// command line such as `"C:\Program Files\App\app.exe" --flag` or
// `C:\Tools\app.exe /x`.
func SplitCommand(cmd string) (exe, args string) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return "", ""
	}
	if cmd[0] == '"' {
		if end := strings.Index(cmd[1:], `"`); end >= 0 {
			return cmd[1 : end+1], strings.TrimSpace(cmd[end+2:])
		}
		return strings.Trim(cmd, `"`), ""
	}
	lower := strings.ToLower(cmd)
	for _, ext := range []string{".exe", ".com", ".bat", ".cmd", ".lnk"} {
		if i := strings.Index(lower, ext); i >= 0 {
			end := i + len(ext)
			if end == len(cmd) || cmd[end] == ' ' || cmd[end] == ',' {
				return cmd[:end], strings.TrimSpace(strings.TrimPrefix(cmd[end:], ","))
			}
		}
	}
	if i := strings.IndexByte(cmd, ' '); i > 0 {
		return cmd[:i], strings.TrimSpace(cmd[i+1:])
	}
	return cmd, ""
}
