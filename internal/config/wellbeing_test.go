package config

import "testing"

func TestOldSettingsGetDefaults(t *testing.T) {
	var s Settings // as saved by 1.4: no breaks, no alerts
	s.Normalize(Settings{})
	if s.Breaks != DefaultBreaks() || !s.Alerts.Sounds || s.Alerts.Volume != 50 {
		t.Fatalf("%+v %+v", s.Breaks, s.Alerts)
	}
	s.Breaks = Breaks{EveryMin: 1, Seconds: 9999, Style: "x", WaterMin: 3, WindDown: "25:99"}
	s.Alerts = Alerts{Sounds: false, Volume: 500}
	s.Normalize(Settings{})
	if s.Breaks.Enabled || s.Breaks.EveryMin != 5 || s.Breaks.Seconds != 600 || s.Breaks.Style != "screen" || s.Breaks.WaterMin != 10 || s.Breaks.WindDown != "" || s.Alerts.Sounds || s.Alerts.Volume != 100 {
		t.Fatalf("%+v %+v", s.Breaks, s.Alerts)
	}
}
