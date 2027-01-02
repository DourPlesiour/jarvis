package devices

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Memory is one memory slot.
type Memory struct {
	Slot  string `json:"slot"`
	MB    int    `json:"mb"` // 0 = empty
	Speed int    `json:"speed"`
	Maker string `json:"maker"`
	Part  string `json:"part"`
}

// Slot is an expansion slot, for example for a graphics card.
type Slot struct {
	Name string `json:"name"`
	Used bool   `json:"used"`
}

// Board is what the motherboard says about itself.
type Board struct {
	Maker    string   `json:"maker"`
	Model    string   `json:"model"`
	BIOS     string   `json:"bios"`
	BIOSDate string   `json:"biosDate"`
	CPU      string   `json:"cpu"`
	Cores    int      `json:"cores"`
	Threads  int      `json:"threads"`
	Memory   []Memory `json:"memory"`
	Slots    []Slot   `json:"slots"`
}

// ParseBoard reads a raw SMBIOS table (with Windows' 8-byte header).
func ParseBoard(raw []byte) Board {
	b := Board{Memory: []Memory{}, Slots: []Slot{}}
	if len(raw) < 8 {
		return b
	}
	t := raw[8:]
	for len(t) >= 4 {
		typ, n := t[0], int(t[1])
		if n < 4 || n > len(t) {
			return b
		}
		rec := t[:n]
		// the strings follow and end with an empty one
		var texts []string
		end := n
		for end < len(t) && t[end] != 0 {
			e := end
			for e < len(t) && t[e] != 0 {
				e++
			}
			texts = append(texts, strings.TrimSpace(string(t[end:e])))
			end = e + 1
		}
		if len(texts) == 0 {
			end++
		}
		end++
		str := func(at int) string {
			if at < len(rec) && rec[at] > 0 && int(rec[at]) <= len(texts) {
				return texts[rec[at]-1]
			}
			return ""
		}
		u8 := func(at int) int {
			if at < len(rec) {
				return int(rec[at])
			}
			return 0
		}
		u16 := func(at int) int {
			if at+2 <= len(rec) {
				return int(binary.LittleEndian.Uint16(rec[at:]))
			}
			return 0
		}
		switch typ {
		case 0:
			b.BIOS, b.BIOSDate = str(5), isoDate(str(8))
		case 2:
			if b.Model == "" {
				b.Maker, b.Model = str(4), str(5)
			}
		case 4:
			if b.CPU == "" {
				b.CPU, b.Cores, b.Threads = str(0x10), u8(0x23), u8(0x25)
			}
		case 9:
			if s := str(4); s != "" {
				b.Slots = append(b.Slots, Slot{s, u8(7) == 4})
			}
		case 17:
			m := Memory{Slot: str(0x10), Maker: str(0x17), Part: str(0x1A), Speed: u16(0x20)}
			if m.Speed == 0 {
				m.Speed = u16(0x15)
			}
			switch size := u16(0x0C); {
			case size == 0 || size == 0xffff:
				m = Memory{Slot: m.Slot}
			case size == 0x7fff && len(rec) >= 0x20:
				m.MB = int(binary.LittleEndian.Uint32(rec[0x1C:]) & 0x7fffffff)
			case size&0x8000 != 0:
				m.MB = (size & 0x7fff) / 1024
			default:
				m.MB = size
			}
			b.Memory = append(b.Memory, m)
		case 127:
			return b
		}
		if end >= len(t) {
			return b
		}
		t = t[end:]
	}
	return b
}

// isoDate turns the BIOS's 05/21/2025 into 2025-05-21.
func isoDate(s string) string {
	var m, d, y int
	if n, _ := fmt.Sscanf(s, "%d/%d/%d", &m, &d, &y); n != 3 {
		return s
	}
	return fmt.Sprintf("%04d-%02d-%02d", y, m, d)
}
