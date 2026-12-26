package storage

import (
	"sort"
	"time"

	"jarvis/internal/store"
)

// Forecast predicts when a drive runs out of space.
type Forecast struct {
	Known       bool    `json:"known"`       // enough history to say anything
	BytesPerDay float64 `json:"bytesPerDay"` // positive = filling up
	DaysLeft    int     `json:"daysLeft"`    // -1 = not filling up
	FullOn      string  `json:"fullOn,omitempty"`
	SpanDays    int     `json:"spanDays"`
}

// Predict fits the trend of used space with the Theil–Sen estimator (the
// median slope between all pairs of samples). One big copy or one big cleanup
// doesn't distort it the way an average would.
func Predict(points []Point, now time.Time) Forecast {
	f := Forecast{DaysLeft: -1}
	if len(points) == 0 {
		return f
	}
	last := points[len(points)-1]
	type xy struct{ x, y float64 }
	var pts []xy
	first := time.Time{}
	for _, p := range points {
		if p.Total != last.Total || p.Total == 0 {
			continue // the drive was resized or replaced: older samples don't count
		}
		t := store.ParseTime(p.TakenAt)
		if first.IsZero() {
			first = t
		}
		pts = append(pts, xy{t.Sub(first).Hours() / 24, float64(p.Total - p.Free)})
	}
	if len(pts) < 5 || pts[len(pts)-1].x < 5 {
		return f
	}
	var slopes []float64
	for i := range pts {
		for j := i + 1; j < len(pts); j++ {
			if dx := pts[j].x - pts[i].x; dx > 0.4 {
				slopes = append(slopes, (pts[j].y-pts[i].y)/dx)
			}
		}
	}
	if len(slopes) == 0 {
		return f
	}
	sort.Float64s(slopes)
	f.Known, f.BytesPerDay, f.SpanDays = true, slopes[len(slopes)/2], int(pts[len(pts)-1].x)
	if f.BytesPerDay > 1<<20 { // under 1 MB a day is noise
		if d := float64(last.Free) / f.BytesPerDay; d < 3650 {
			f.DaysLeft = int(d)
			f.FullOn = now.AddDate(0, 0, f.DaysLeft).Format("2006-01-02")
		}
	}
	return f
}
