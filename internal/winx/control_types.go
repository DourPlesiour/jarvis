package winx

// AudioDevice is a speaker, headphone or microphone Windows knows about.
type AudioDevice struct {
	ID        string `json:"id"`
	GUID      string `json:"guid"`
	Name      string `json:"name"`    // Headphones (AULA-G7)
	Adapter   string `json:"adapter"` // AULA-G7
	Output    bool   `json:"output"`
	Form      string `json:"form"`  // speakers | headphones | headset | display | digital | line | microphone | other
	State     string `json:"state"` // active | disabled | unplugged
	Default   bool   `json:"default"`
	DefaultCm bool   `json:"defaultCalls"`
	Volume    int    `json:"volume"` // 0–100
	Muted     bool   `json:"muted"`
	Balance   int    `json:"balance"` // -100 left … 100 right
	Channels  int    `json:"channels"`
	Bluetooth bool   `json:"bluetooth"`
}

// AudioSession is one app in the volume mixer.
type AudioSession struct {
	Key    string `json:"key"`
	PID    uint32 `json:"pid"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Volume int    `json:"volume"`
	Muted  bool   `json:"muted"`
	Active bool   `json:"active"` // playing now
	System bool   `json:"system"` // Windows' own sounds
}

// PnpDevice is a device exactly as Windows lists it.
type PnpDevice struct {
	ID, Parent, Name, BusName, Maker, Class, Service string
	Problem                                          uint32 // 0 = works, 22 = turned off
}

// Radio is the Bluetooth or Wi-Fi switch.
type Radio struct {
	Kind  string `json:"kind"` // bluetooth | wifi | mobile
	Name  string `json:"name"`
	State string `json:"state"` // on | off | disabled | unknown
}

// BluetoothDevice is a paired device.
type BluetoothDevice struct {
	Address   string `json:"address"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Connected bool   `json:"connected"`
}

// Screen is a monitor whose brightness can be set over its cable.
type Screen struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	Brightness int    `json:"brightness"` // percent
	Supported  bool   `json:"supported"`
}

// PowerAbilities says what this computer can do.
type PowerAbilities struct {
	Sleep      bool   `json:"sleep"`
	Hibernate  bool   `json:"hibernate"`
	UEFI       bool   `json:"uefi"`
	WakeTimers string `json:"wakeTimers"` // on | off | important | unknown
}

// TrayIcon is an icon beside the clock.
type TrayIcon struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Tip   string `json:"tip"`
	Path  string `json:"path"`
	Icon  []byte `json:"icon"`  // PNG (base64 in JSON)
	Shown bool   `json:"shown"` // on the taskbar instead of behind the arrow
}

// Desktop is the picture Windows itself shows on one monitor.
type Desktop struct {
	Monitor string `json:"monitor"`
	Picture string `json:"picture"`
}
