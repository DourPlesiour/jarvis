package wellbeing

import (
	"bytes"
	"encoding/binary"
	"math"
)

// notes of each chime, in Hz. Short, soft and different enough to tell apart.
var chimes = map[string][]float64{
	"warn":  {659.25},
	"start": {783.99, 587.33},
	"end":   {523.25, 659.25, 783.99},
}

// Chime renders a soft bell as a 16-bit mono WAV. volume is 1–100.
func Chime(kind string, volume int) []byte {
	notes, ok := chimes[kind]
	if !ok || volume <= 0 {
		return nil
	}
	const rate, gap = 44100, 0.16
	n := int((gap*float64(len(notes)-1) + 0.9) * rate)
	amp := 0.35 * math.Pow(float64(min(volume, 100))/100, 1.6)
	data := make([]int16, n)
	for i := range data {
		t, v := float64(i)/rate, 0.0
		for k, f := range notes {
			if d := t - gap*float64(k); d >= 0 {
				env := math.Min(1, d/0.008) * math.Exp(-5*d)
				v += env * (math.Sin(2*math.Pi*f*d) + 0.25*math.Sin(4*math.Pi*f*d)*math.Exp(-6*d))
			}
		}
		data[i] = int16(math.Max(-1, math.Min(1, v*amp)) * math.Min(1, float64(n-i)/2000) * 32767)
	}
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	w(uint32(36 + 2*n))
	b.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(1))
	w(uint16(1))
	w(uint32(rate))
	w(uint32(rate * 2))
	w(uint16(2))
	w(uint16(16))
	b.WriteString("data")
	w(uint32(2 * n))
	w(data)
	return b.Bytes()
}
