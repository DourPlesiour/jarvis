package storage

import (
	"testing"
	"time"

	"jarvis/internal/store"
)

func TestPredict(t *testing.T) {
	now := time.Now()
	const gb = 1 << 30
	pts := func(used func(i int) uint64) (out []Point) {
		for i := 0; i < 30; i++ {
			out = append(out, Point{TakenAt: store.FormatTime(now.AddDate(0, 0, i-29)), Total: 1000 * gb, Free: 1000*gb - used(i)})
		}
		return
	}
	// 2 GB a day, with one 300 GB file that came and went
	f := Predict(pts(func(i int) uint64 {
		u := uint64(700+2*i) * gb
		if i == 12 {
			u += 200 * gb
		}
		return u
	}), now)
	if !f.Known || f.DaysLeft < 115 || f.DaysLeft > 125 {
		t.Fatalf("%+v", f)
	}
	if f := Predict(pts(func(i int) uint64 { return 500 * gb }), now); !f.Known || f.DaysLeft != -1 {
		t.Fatalf("flat: %+v", f)
	}
	if f := Predict(pts(func(i int) uint64 { return 500 * gb })[:3], now); f.Known {
		t.Fatal("three points are not a trend")
	}
}
