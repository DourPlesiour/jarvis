package insights

import (
	"testing"
	"time"
)

func TestScoreAndOrder(t *testing.T) {
	now := time.Now()
	good := Input{Now: now, DBHealthy: true, SafetyLock: true, LastBackup: now, CleanupAt: now, Drives: []Drive{{Name: "C:", Total: 500 << 30, Free: 250 << 30, System: true, DaysLeft: -1}}}
	if r := Evaluate(good); r.Score != 100 || len(r.Actions) != 0 {
		t.Fatalf("%+v", r)
	}
	bad := good
	bad.Drives = []Drive{{Name: "D:", Total: 1000 << 30, Free: 10 << 30, DaysLeft: 9}}
	bad.MemLoad, bad.LastBackup, bad.OverdueInvoices = 95, time.Time{}, 2
	r := Evaluate(bad)
	if r.Score >= 55 || r.Actions[0].Key != "drive-D:" {
		t.Fatalf("%+v", r)
	}
	for _, a := range r.Actions {
		if a.Area == "money" {
			t.Fatal("money shown while finance is locked")
		}
	}
	sum := 0
	for _, p := range r.Parts {
		if p.Score < 0 || p.Score > p.Max {
			t.Fatal(p)
		}
		sum += p.Max
	}
	if sum != 100 {
		t.Fatal(sum)
	}
}
