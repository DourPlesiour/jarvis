//go:build !windows && !darwin

package winx

import "time"

// IdleTime is only known on Windows.
func IdleTime() time.Duration { return 0 }

// FullScreenApp is only known on Windows.
func FullScreenApp() bool { return false }

// LockWorkStation is only available on Windows.
func LockWorkStation() error { return ErrUnsupported }

// DeviceInUse is only known on Windows.
func DeviceInUse() string { return "" }

// PlayWAV is only available on Windows.
func PlayWAV(b []byte) error { return ErrUnsupported }
