// Package config defines Jarvis's user settings, their defaults and the
// on-disk locations of application data.
package config

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"jarvis/internal/store"
)

// AppName is the product name used for folders, the window title and the registry.
const AppName = "Jarvis"

// Version is stamped at build time with -ldflags "-X jarvis/internal/config.Version=..."
var Version = "5.0.0"

// Settings holds every user-adjustable option. Zero values are replaced by
// defaults in Normalize so older databases pick up new options automatically.
type Settings struct {
	Theme            string `json:"theme"` // system | dark | light
	SidebarCollapsed bool   `json:"sidebarCollapsed"`
	StartWithWindows bool   `json:"startWithWindows"`
	StartMinimized   bool   `json:"startMinimized"`
	TrayEnabled      bool   `json:"trayEnabled"`
	CloseToTray      bool   `json:"closeToTray"`

	// Safety
	SafetyLock    bool     `json:"safetyLock"`
	PersonalRoots []string `json:"personalRoots"`

	Breaks Breaks `json:"breaks"`
	Alerts Alerts `json:"alerts"`

	OfflineMode bool `json:"offlineMode"` // never use the internet
	Calm        bool `json:"calm"`        // no animations

	// Organizer
	OrganizerDefaultFolder string `json:"organizerDefaultFolder"`
	OrganizerSkipHidden    bool   `json:"organizerSkipHidden"`

	// Cleanup
	DuplicateMinBytes int64    `json:"duplicateMinBytes"`
	LargeFileMB       int64    `json:"largeFileMB"`
	OldFileDays       int      `json:"oldFileDays"`
	InstallerAgeDays  int      `json:"installerAgeDays"`
	TempAgeHours      int      `json:"tempAgeHours"`
	CleanupRoots      []string `json:"cleanupRoots"`
	QuarantineDir     string   `json:"quarantineDir"`
	QuarantineDays    int      `json:"quarantineDays"`

	// Inventory
	IncludeStoreApps bool `json:"includeStoreApps"`

	// Wireless transfer
	TransferDir          string `json:"transferDir"`
	RecordingsDir        string `json:"recordingsDir"`
	TransferPort         int    `json:"transferPort"`
	TransferIdleMinutes  int    `json:"transferIdleMinutes"`
	TransferMaxMinutes   int    `json:"transferMaxMinutes"`
	TransferMaxFileGB    int    `json:"transferMaxFileGB"`
	TransferConfirm      bool   `json:"transferConfirm"`
	TransferInterface    string `json:"transferInterface"` // preferred LAN IP, empty = auto
	RecordingWavBitDepth int    `json:"recordingWavBitDepth"`
	RecordingNamePattern string `json:"recordingNamePattern"`

	// Backup
	BackupDir          string `json:"backupDir"`
	AutoBackupDays     int    `json:"autoBackupDays"`
	BackupKeep         int    `json:"backupKeep"`
	HistoryRetainDays  int    `json:"historyRetainDays"`
	StorageSnapshotHrs int    `json:"storageSnapshotHours"`
}

// Paths groups the folders Jarvis writes to.
type Paths struct {
	DataDir    string `json:"dataDir"`
	DBPath     string `json:"dbPath"`
	LogDir     string `json:"logDir"`
	CertDir    string `json:"certDir"`
	WebViewDir string `json:"webViewDir"`
	TempDir    string `json:"tempDir"`
	Portable   bool   `json:"portable"` // started with -data: nothing is written outside DataDir by default
}

// ResolvePaths returns the application-data layout. On Windows this is
// %LOCALAPPDATA%\Jarvis, which survives uninstall so history and backups are kept.
func ResolvePaths(override string) Paths {
	base := override
	if abs, err := filepath.Abs(override); override != "" && err == nil {
		base = abs
	}
	if base == "" {
		if runtime.GOOS == "windows" {
			base = os.Getenv("LOCALAPPDATA")
		}
		if base == "" {
			if d, err := os.UserConfigDir(); err == nil {
				base = d
			} else {
				base = os.TempDir()
			}
		}
		base = filepath.Join(base, AppName)
	}
	return Paths{
		DataDir:    base,
		DBPath:     filepath.Join(base, "jarvis.db"),
		LogDir:     filepath.Join(base, "Logs"),
		CertDir:    filepath.Join(base, "Certificates"),
		WebViewDir: filepath.Join(base, "WebView2"),
		TempDir:    filepath.Join(base, "Temp"),
		Portable:   override != "",
	}
}

// OutputDocuments is where backups, invoices and finance files go: the user's
// Documents folder, or a folder inside DataDir when Jarvis was started with
// its own data folder (so tests and portable copies never touch Documents).
func (p Paths) OutputDocuments(k Known) string {
	if p.Portable {
		return filepath.Join(p.DataDir, "Documents")
	}
	return k.Documents
}

// EnsureDirs creates the application-data folders.
func (p Paths) EnsureDirs() error {
	for _, d := range []string{p.DataDir, p.LogDir, p.CertDir, p.WebViewDir, p.TempDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// Known holds resolved personal folders used to build defaults.
type Known struct {
	Home      string
	Documents string
	Downloads string
	Desktop   string
	Music     string
	Pictures  string
	Videos    string
}

// Defaults returns factory settings for the given folders.
func Defaults(k Known, p Paths) Settings {
	return Settings{
		Theme:                  "system",
		TrayEnabled:            true,
		CloseToTray:            false,
		SafetyLock:             true,
		OrganizerDefaultFolder: k.Downloads,
		OrganizerSkipHidden:    true,
		DuplicateMinBytes:      1024,
		LargeFileMB:            1024,
		OldFileDays:            365,
		InstallerAgeDays:       30,
		TempAgeHours:           24,
		CleanupRoots:           nonEmpty(k.Downloads, k.Desktop, k.Documents, k.Pictures, k.Videos, k.Music),
		QuarantineDir:          filepath.Join(p.DataDir, "Quarantine"),
		QuarantineDays:         30,
		IncludeStoreApps:       true,
		TransferDir:            filepath.Join(k.Downloads, "Jarvis Transfers"),
		RecordingsDir:          filepath.Join(k.Music, "Jarvis Voice-overs"),
		TransferPort:           47820,
		TransferIdleMinutes:    15,
		TransferMaxMinutes:     120,
		TransferMaxFileGB:      10,
		TransferConfirm:        true,
		RecordingWavBitDepth:   24,
		RecordingNamePattern:   "Voice-over {date} {time}",
		BackupDir:              filepath.Join(p.OutputDocuments(k), "Jarvis Backups"),
		AutoBackupDays:         7,
		BackupKeep:             8,
		HistoryRetainDays:      365,
		StorageSnapshotHrs:     24,
		Breaks:                 DefaultBreaks(),
		Alerts:                 Alerts{Sounds: true, Volume: 50},
	}
}

func nonEmpty(v ...string) []string {
	out := []string{}
	for _, s := range v {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Normalize fills missing or out-of-range values from defaults.
func (s *Settings) Normalize(d Settings) {
	s.Breaks.normalize()
	s.Alerts.normalize()
	if s.Theme != "dark" && s.Theme != "light" && s.Theme != "system" {
		s.Theme = d.Theme
	}
	if s.OrganizerDefaultFolder == "" {
		s.OrganizerDefaultFolder = d.OrganizerDefaultFolder
	}
	if s.DuplicateMinBytes <= 0 {
		s.DuplicateMinBytes = d.DuplicateMinBytes
	}
	if s.LargeFileMB <= 0 {
		s.LargeFileMB = d.LargeFileMB
	}
	if s.OldFileDays <= 0 {
		s.OldFileDays = d.OldFileDays
	}
	if s.InstallerAgeDays <= 0 {
		s.InstallerAgeDays = d.InstallerAgeDays
	}
	if s.TempAgeHours <= 0 {
		s.TempAgeHours = d.TempAgeHours
	}
	if s.CleanupRoots == nil {
		s.CleanupRoots = d.CleanupRoots
	}
	if s.PersonalRoots == nil {
		s.PersonalRoots = []string{}
	}
	if s.QuarantineDir == "" {
		s.QuarantineDir = d.QuarantineDir
	}
	if s.QuarantineDays <= 0 {
		s.QuarantineDays = d.QuarantineDays
	}
	if s.TransferDir == "" {
		s.TransferDir = d.TransferDir
	}
	if s.RecordingsDir == "" {
		s.RecordingsDir = d.RecordingsDir
	}
	if s.TransferPort < 1024 || s.TransferPort > 65535 {
		s.TransferPort = d.TransferPort
	}
	if s.TransferIdleMinutes <= 0 || s.TransferIdleMinutes > 240 {
		s.TransferIdleMinutes = d.TransferIdleMinutes
	}
	if s.TransferMaxMinutes <= 0 || s.TransferMaxMinutes > 720 {
		s.TransferMaxMinutes = d.TransferMaxMinutes
	}
	if s.TransferMaxFileGB <= 0 || s.TransferMaxFileGB > 64 {
		s.TransferMaxFileGB = d.TransferMaxFileGB
	}
	if s.RecordingWavBitDepth != 16 && s.RecordingWavBitDepth != 24 {
		s.RecordingWavBitDepth = d.RecordingWavBitDepth
	}
	if s.RecordingNamePattern == "" {
		s.RecordingNamePattern = d.RecordingNamePattern
	}
	if s.BackupDir == "" {
		s.BackupDir = d.BackupDir
	}
	if s.AutoBackupDays < 0 {
		s.AutoBackupDays = d.AutoBackupDays
	}
	if s.BackupKeep <= 0 {
		s.BackupKeep = d.BackupKeep
	}
	if s.HistoryRetainDays < 0 {
		s.HistoryRetainDays = d.HistoryRetainDays
	}
	if s.StorageSnapshotHrs <= 0 {
		s.StorageSnapshotHrs = d.StorageSnapshotHrs
	}
}

// Manager loads and saves settings with an in-memory cache.
type Manager struct {
	mu       sync.RWMutex
	db       *store.DB
	defaults Settings
	cur      Settings
}

const settingsKey = "app.settings"

// NewManager loads settings from the database, writing defaults on first run.
func NewManager(db *store.DB, defaults Settings) (*Manager, error) {
	m := &Manager{db: db, defaults: defaults}
	var s Settings
	found, err := db.GetSetting(settingsKey, &s)
	if err != nil {
		return nil, err
	}
	if !found {
		s = defaults
	}
	s.Normalize(defaults)
	// The permanent safety lock always starts enabled; turning it off lasts
	// only until Jarvis restarts.
	s.SafetyLock = true
	m.cur = s
	return m, db.SetSetting(settingsKey, s)
}

// Get returns a copy of the current settings.
func (m *Manager) Get() Settings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.cur
	s.CleanupRoots = append([]string(nil), m.cur.CleanupRoots...)
	s.PersonalRoots = append([]string{}, m.cur.PersonalRoots...)
	return s
}

// Defaults returns factory defaults.
func (m *Manager) Defaults() Settings { return m.defaults }

// Save validates and persists new settings.
func (m *Manager) Save(s Settings) (Settings, error) {
	s.Normalize(m.defaults)
	if err := m.db.SetSetting(settingsKey, s); err != nil {
		return m.Get(), err
	}
	m.mu.Lock()
	m.cur = s
	m.mu.Unlock()
	return s, nil
}

// Update applies fn to a copy of the settings and saves the result.
func (m *Manager) Update(fn func(*Settings)) (Settings, error) {
	s := m.Get()
	fn(&s)
	return m.Save(s)
}
