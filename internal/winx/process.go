package winx

// ProcessInfo is one running program at one moment.
type ProcessInfo struct {
	PID      uint32
	Name     string // chrome.exe
	Path     string // empty when Windows doesn't let us see it
	CPUTime  uint64 // total processor time used so far, in 100 ns units
	Memory   uint64 // working set, bytes
	Started  int64  // creation time (100 ns units), identifies the process
	Readable bool
}
