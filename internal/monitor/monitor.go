// Package monitor shows what is using the processor and memory right now.
package monitor

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"jarvis/internal/winx"
)

// Proc is one process of a program.
type Proc struct {
	PID     uint32 `json:"pid"`
	Started string `json:"started"` // identifies the process (a string: too big for JavaScript numbers)
}

// Program groups the processes of one executable (a browser has dozens).
type Program struct {
	Name      string  `json:"name"`
	Path      string  `json:"path"`
	CPU       float64 `json:"cpu"` // percent of the whole processor
	Memory    uint64  `json:"memory"`
	Count     int     `json:"count"`
	Protected bool    `json:"protected"` // part of Windows or Jarvis itself
	Why       string  `json:"why,omitempty"`
	Procs     []Proc  `json:"procs"`
}

// Snapshot is the state at one moment.
type Snapshot struct {
	System   winx.SystemInfo `json:"system"`
	Programs []Program       `json:"programs"`
	Total    int             `json:"total"`   // running processes
	Warming  bool            `json:"warming"` // first reading: no CPU figures yet
}

// Monitor keeps the previous reading to work out CPU use.
type Monitor struct {
	WindowsDir string

	mu   sync.Mutex
	at   time.Time
	prev map[string]uint64
	last *Snapshot
}

var systemNames = map[string]bool{"system": true, "registry": true, "memory compression": true, "secure system": true, "csrss.exe": true, "smss.exe": true, "wininit.exe": true,
	"winlogon.exe": true, "services.exe": true, "lsass.exe": true, "svchost.exe": true, "dwm.exe": true, "explorer.exe": true, "fontdrvhost.exe": true, "msmpeng.exe": true}

// protected says why a program can't be ended from Jarvis ("" = it can).
func (m *Monitor) protected(name, path string) string {
	if winx.SystemProgram(name, path) {
		return "Part of macOS"
	}
	if systemNames[strings.ToLower(name)] {
		return "Part of Windows"
	}
	if path == "" {
		return winx.Local("Windows doesn't let Jarvis see this program")
	}
	low := strings.ToLower(filepath.Clean(path))
	if m.WindowsDir != "" && strings.HasPrefix(low, strings.ToLower(filepath.Clean(m.WindowsDir))+string(filepath.Separator)) {
		return "Part of Windows"
	}
	if exe, err := os.Executable(); err == nil && strings.EqualFold(exe, path) {
		return "This is Jarvis"
	}
	return ""
}

// Why says why a program can't be closed from Jarvis ("" = it can).
func (m *Monitor) Why(path string) string { return m.protected(filepath.Base(path), path) }

func key(p winx.ProcessInfo) string { return fmt.Sprintf("%d/%d", p.PID, p.Started) }

// Read takes a reading. Calls closer than half a second apart share one.
func (m *Monitor) Read() (*Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last != nil && time.Since(m.at) < 500*time.Millisecond {
		return m.last, nil
	}
	list, err := winx.Processes()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	window := float64(now.Sub(m.at).Nanoseconds()/100) * float64(runtime.NumCPU())
	warming := m.prev == nil || now.Sub(m.at) > 30*time.Second
	s := &Snapshot{System: winx.GetSystemInfo(), Total: len(list), Programs: []Program{}, Warming: warming}
	cur := make(map[string]uint64, len(list))
	groups := map[string]*Program{}
	for _, p := range list {
		id := strings.ToLower(p.Path)
		if id == "" {
			id = strings.ToLower(p.Name)
		}
		g := groups[id]
		if g == nil {
			why := m.protected(p.Name, p.Path)
			g = &Program{Name: strings.TrimSuffix(strings.TrimSuffix(p.Name, ".exe"), ".EXE"), Path: p.Path, Protected: why != "", Why: why, Procs: []Proc{}}
			groups[id] = g
		}
		g.Count++
		g.Memory += p.Memory
		g.Procs = append(g.Procs, Proc{p.PID, fmt.Sprint(p.Started)})
		k := key(p)
		cur[k] = p.CPUTime
		if before, ok := m.prev[k]; ok && !warming && p.CPUTime >= before && window > 0 {
			g.CPU += float64(p.CPUTime-before) * 100 / window
		}
	}
	for _, g := range groups {
		s.Programs = append(s.Programs, *g)
	}
	sort.Slice(s.Programs, func(i, j int) bool { return s.Programs[i].Memory > s.Programs[j].Memory })
	m.prev, m.at, m.last = cur, now, s
	return s, nil
}

// End closes every process of a program. Programs that belong to Windows, and
// Jarvis itself, are refused.
func (m *Monitor) End(path string) (int, error) {
	list, err := winx.Processes()
	if err != nil {
		return 0, err
	}
	n, found := 0, false
	var last error
	for _, p := range list {
		if p.Path == "" || !strings.EqualFold(p.Path, path) {
			continue
		}
		found = true
		if why := m.protected(p.Name, p.Path); why != "" {
			return n, fmt.Errorf("%s can't be ended from Jarvis: %s", p.Name, strings.ToLower(why[:1])+why[1:])
		}
		if err := winx.EndProcess(p.PID, p.Started); err != nil {
			last = err
			continue
		}
		n++
	}
	if !found {
		return 0, fmt.Errorf("that program isn't running any more")
	}
	if n == 0 && last != nil {
		return 0, last
	}
	return n, nil
}
