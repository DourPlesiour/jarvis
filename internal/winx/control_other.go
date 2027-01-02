//go:build !windows

package winx

import "time"

func AudioDevices() ([]AudioDevice, error)           { return nil, ErrUnsupported }
func SetAudioVolume(id string, v int) error          { return ErrUnsupported }
func SetAudioMute(id string, m bool) error           { return ErrUnsupported }
func SetAudioBalance(id string, b int) error         { return ErrUnsupported }
func SetDefaultAudio(id string) error                { return ErrUnsupported }
func SetAudioEnabled(id string, on bool) error       { return ErrUnsupported }
func ConnectBluetoothAudio(id string, on bool) error { return ErrUnsupported }
func AudioSessions() ([]AudioSession, error)         { return nil, ErrUnsupported }
func SetSessionVolume(key string, v int) error       { return ErrUnsupported }
func SetSessionMute(key string, m bool) error        { return ErrUnsupported }
func EqualizerEngine() (string, string)              { return "", "" }
func EqualizerAttached(guid string) bool             { return false }
func PnpDevices() ([]PnpDevice, error)               { return nil, ErrUnsupported }
func SetDeviceEnabled(id string, on bool) error      { return ErrUnsupported }
func RestartDevice(id string) error                  { return ErrUnsupported }
func EjectDevice(id string) error                    { return ErrUnsupported }
func Radios() ([]Radio, error)                       { return nil, ErrUnsupported }
func SetRadio(kind string, on bool) error            { return ErrUnsupported }
func BluetoothDevices() []BluetoothDevice            { return nil }
func RemoveBluetoothDevice(address string) error     { return ErrUnsupported }
func Screens() []Screen                              { return nil }
func SetBrightness(index, percent int) error         { return ErrUnsupported }
func FirmwareTable() []byte                          { return nil }
func PowerAction(action string, force bool) error    { return ErrUnsupported }
func GetPowerAbilities() PowerAbilities              { return PowerAbilities{WakeTimers: "unknown"} }
func AllowWakeTimers() error                         { return ErrUnsupported }
func SetWake(at time.Time) error                     { return ErrUnsupported }
func StayAwake()                                     {}

func TrayIcons() ([]TrayIcon, error)           { return nil, ErrUnsupported }
func SetTrayShown(key string, on bool) error   { return ErrUnsupported }
func OpenProgram(path string) error            { return ErrUnsupported }
func Desktops() ([]Desktop, error)             { return nil, ErrUnsupported }
func SetDesktop(monitor, picture string) error { return ErrUnsupported }
func WallpaperEngine() string                  { return "" }
