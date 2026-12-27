package winx

import (
	"os"
	"sync"
	"time"
)

var (
	idleMu sync.Mutex
	idleAt time.Time
	idleV  time.Duration
	awakeV bool
)

// look reads both values at most every 5 seconds; they are asked for often.
func look() {
	if time.Since(idleAt) < 5*time.Second {
		return
	}
	idleAt = time.Now()
	idleV, awakeV = 0, false
	if out, err := run(4*time.Second, "/usr/sbin/ioreg", "-r", "-d", "1", "-k", "HIDIdleTime"); err == nil {
		idleV = parseIdle(out)
	}
	if out, err := run(4*time.Second, "/usr/bin/pmset", "-g", "assertions"); err == nil {
		awakeV = parseDisplayAwake(out)
	}
}

// IdleTime is the time since the last key press or mouse movement.
func IdleTime() time.Duration {
	idleMu.Lock()
	defer idleMu.Unlock()
	look()
	return idleV
}

// FullScreenApp reports whether a film, call or presentation keeps the screen
// on. macOS doesn't tell other programs what is full screen.
func FullScreenApp() bool {
	idleMu.Lock()
	defer idleMu.Unlock()
	look()
	return awakeV
}

// LockWorkStation turns the display off. It locks when "Require password
// after display is turned off" is set to immediately.
func LockWorkStation() error {
	_, err := run(10*time.Second, "/usr/bin/pmset", "displaysleepnow")
	return err
}

// DeviceInUse can't be read on a Mac; calls keep the screen on, which
// FullScreenApp notices.
func DeviceInUse() string { return "" }

// PlayWAV plays a short sound.
func PlayWAV(b []byte) error {
	f, err := os.CreateTemp("", "jarvis-*.wav")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	f.Close()
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	go func() {
		run(30*time.Second, "/usr/bin/afplay", f.Name())
		os.Remove(f.Name())
	}()
	return nil
}
