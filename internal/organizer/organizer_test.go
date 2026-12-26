package organizer

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"jarvis/internal/testutil"
)

func TestPlanAndApplyByCategory(t *testing.T) {
	e := testutil.New(t)
	o := &Organizer{DB: e.DB, Guard: e.Guard, Exec: e.Exec}
	d := e.Downloads
	files := map[string]string{"holiday.jpg": "Images", "song.mp3": "Audio", "cut.prproj": "Creative Projects",
		"setup.msi": "Programs", "notes.pdf": "Documents", "weird.xyz123": "Other"}
	for n := range files {
		testutil.Write(t, filepath.Join(d, n), n, 48*time.Hour)
	}
	testutil.Write(t, filepath.Join(d, "big.iso.crdownload"), "partial", time.Hour)
	testutil.Write(t, filepath.Join(d, "fresh.zip"), "just downloaded", 0)
	testutil.Write(t, filepath.Join(d, "desktop.ini"), "x", time.Hour)
	testutil.Write(t, filepath.Join(d, "Images", "holiday.jpg"), "already there", time.Hour)

	plan, err := o.BuildPlan(context.Background(), Request{Folder: d, Mode: "category"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Moves != 6 || plan.Skipped != 3 || plan.Renamed != 1 {
		t.Fatalf("moves=%d skipped=%d renamed=%d items=%+v", plan.Moves, plan.Skipped, plan.Renamed, plan.Items)
	}
	for _, it := range plan.Items {
		if it.Status == "move" || it.Status == "renamed" {
			if got := filepath.Base(filepath.Dir(it.Dst)); got != files[it.Name] {
				t.Errorf("%s -> %s, want folder %s", it.Name, got, files[it.Name])
			}
		}
	}
	res, err := o.Apply(context.Background(), plan, false, nil)
	if err != nil || res.Operation.Succeeded != 6 {
		t.Fatalf("apply %v %+v", err, res)
	}
	if testutil.Read(t, filepath.Join(d, "Images", "holiday.jpg")) != "already there" ||
		testutil.Read(t, filepath.Join(d, "Images", "holiday (1).jpg")) != "holiday.jpg" {
		t.Fatal("conflict handling wrong")
	}
	if !testutil.Exists(filepath.Join(d, "big.iso.crdownload")) || !testutil.Exists(filepath.Join(d, "fresh.zip")) {
		t.Fatal("in-progress downloads must not move")
	}
	if _, err := e.Exec.Undo(res.Operation.ID); err != nil {
		t.Fatal(err)
	}
	if !testutil.Exists(filepath.Join(d, "cut.prproj")) || testutil.Exists(filepath.Join(d, "Creative Projects")) {
		t.Fatal("undo should restore files and remove created folders")
	}
}

func TestRulesAndTemplates(t *testing.T) {
	e := testutil.New(t)
	o := &Organizer{DB: e.DB, Guard: e.Guard, Exec: e.Exec}
	if _, err := o.SaveRule(Rule{Name: "Invoices", Enabled: true, Priority: 1, Conditions: Conditions{NameContains: "invoice", Extensions: []string{".PDF"}}, Destination: `Finance\{year}`}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.SaveRule(Rule{Name: "bad", Destination: "{nope}"}); err == nil {
		t.Fatal("unknown token must be rejected")
	}
	testutil.Write(t, filepath.Join(e.Downloads, "Invoice-123.pdf"), "inv", 72*time.Hour)
	testutil.Write(t, filepath.Join(e.Downloads, "manual.pdf"), "m", 72*time.Hour)
	plan, err := o.BuildPlan(context.Background(), Request{Folder: e.Downloads, Mode: "rules"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	year := time.Now().Add(-72 * time.Hour).Format("2006")
	for _, it := range plan.Items {
		switch it.Name {
		case "Invoice-123.pdf":
			if it.Rule != "Invoices" || filepath.Base(filepath.Dir(it.Dst)) != year {
				t.Errorf("rule not applied: %+v", it)
			}
		case "manual.pdf":
			if filepath.Base(filepath.Dir(it.Dst)) != "Documents" {
				t.Errorf("fallback wrong: %+v", it)
			}
		}
	}
}

func TestRefusesProtectedFoldersAndSchedules(t *testing.T) {
	e := testutil.New(t)
	o := &Organizer{DB: e.DB, Guard: e.Guard, Exec: e.Exec}
	if _, err := o.BuildPlan(context.Background(), Request{Folder: e.Windows}, nil); err == nil {
		t.Fatal("must refuse Windows folder")
	}
	if _, err := o.BuildPlan(context.Background(), Request{Folder: e.Programs}, nil); err == nil {
		t.Fatal("must refuse Program Files")
	}
	p, err := o.BuildPlan(context.Background(), Request{Folder: e.Other}, nil)
	if err != nil || p.Needs != "level4" {
		t.Fatalf("unknown folder needs level4 ack: %v %+v", err, p)
	}
	if _, err := o.SaveSchedule(Schedule{Folder: e.Other, IntervalMinutes: 60, Enabled: true}); err == nil {
		t.Fatal("schedules must be limited to personal folders")
	}
	s, err := o.SaveSchedule(Schedule{Folder: e.Downloads, IntervalMinutes: 60, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(e.Downloads, "a.png"), "x", 3*time.Hour)
	notes := o.RunDueSchedules(context.Background(), 0)
	if len(notes) != 1 || !testutil.Exists(filepath.Join(e.Downloads, "Images", "a.png")) {
		t.Fatalf("schedule did not run: %v", notes)
	}
	list, _ := o.ListSchedules()
	if list[0].ID != s.ID || list[0].LastOperationID == 0 {
		t.Fatalf("schedule not recorded: %+v", list)
	}
	if n := o.RunDueSchedules(context.Background(), 0); len(n) != 0 {
		t.Fatal("should not run again before interval")
	}
}
