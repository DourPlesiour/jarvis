package work

import (
	"path/filepath"
	"testing"
	"time"

	"jarvis/internal/finance"
	"jarvis/internal/store"
)

func setup(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "jarvis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.Local)
	f := finance.New(db, dir, dir, nil)
	f.Now = func() time.Time { return now }
	if _, err := db.Exec(`INSERT INTO fin_rates(fetched_at,source,usd_bdt,usd_aud) VALUES(?,?,?,?)`, store.Now(), "test", "120", "1.5"); err != nil {
		t.Fatal(err)
	}
	s := New(db, f)
	s.Now = func() time.Time { return now }
	return s, &now
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestTimerBillingAndFreedHours(t *testing.T) {
	s, now := setup(t)
	a := must[*Project](t)(s.SaveProject(Project{Name: "Site", ClientName: "Acme", Rate: 5000, Currency: "USD"}))
	b := must[*Project](t)(s.SaveProject(Project{Name: "Internal"}))
	if _, err := s.SaveProject(Project{Name: "site"}); err == nil {
		t.Fatal("duplicate name accepted")
	}
	must[*Entry](t)(s.Start(a.ID, 0, "Design"))
	*now = now.Add(90 * time.Minute)
	must[*Entry](t)(s.Start(b.ID, 0, "")) // stops the first
	*now = now.Add(30 * time.Minute)
	must[*Entry](t)(s.Stop())
	if e, err := s.Stop(); e != nil || err != nil {
		t.Fatalf("second stop: %v %v", e, err)
	}
	if err := s.SaveEntry(Entry{ProjectID: a.ID, Note: "Build", Day: "2026-11-17", Seconds: 3600, Billable: true}); err != nil {
		t.Fatal(err)
	}
	o := must[*Overview](t)(s.Overview())
	if o.Unbilled["USD"] != 12500 || o.TodaySecs != 7200 || o.WeekSecs != 10800 {
		t.Fatalf("overview %+v", o)
	}
	inv := must[*finance.Invoice](t)(s.Bill(a.ID))
	if int64(inv.Totals.Total) != 12500 || len(inv.Lines) != 2 || inv.Status != "draft" {
		t.Fatalf("invoice %+v", inv)
	}
	if _, err := s.Bill(a.ID); err == nil {
		t.Fatal("billed the same time twice")
	}
	list := must[[]Entry](t)(s.Entries("", "", a.ID))
	if !list[0].Billed || s.DeleteEntry(list[0].ID) == nil {
		t.Fatal("billed time must be protected")
	}
	if s.DeleteProject(a.ID) == nil {
		t.Fatal("project with time deleted")
	}
	if err := s.Finance.DeleteInvoice(inv.ID, false); err != nil {
		t.Fatal(err)
	}
	if p := must[*Project](t)(s.Project(a.ID)); p.Unbilled != 12500 {
		t.Fatalf("hours not freed: %+v", p)
	}
	if _, err := s.Bill(b.ID); err == nil {
		t.Fatal("billed a project without a rate")
	}
}

func TestTasksRemindOnce(t *testing.T) {
	s, now := setup(t)
	n := 0
	s.Notify = func(_, _ string) { n++ }
	id := must[int64](t)(s.SaveTask(Task{Title: "Send invoice", DueDate: "2026-11-18"}))
	must[int64](t)(s.SaveTask(Task{Title: "Later", DueDate: "2026-11-25"}))
	s.Tick()
	s.Tick()
	if n != 1 {
		t.Fatalf("%d reminders", n)
	}
	*now = now.AddDate(0, 0, 1)
	s.Tick()
	if l := must[[]Task](t)(s.Tasks(false, 0)); n != 1 || !l[0].Overdue {
		t.Fatalf("n=%d %+v", n, l[0])
	}
	must[int64](t)(s.SaveTask(Task{ID: id, Title: "Send invoice", DueDate: "2026-11-19"}))
	s.Tick()
	if n != 2 {
		t.Fatal("moving the date should remind again")
	}
	if s.SetTaskDone(id, true) != nil || len(must[[]Task](t)(s.Tasks(true, 0))) != 1 {
		t.Fatal("done list")
	}
	if _, err := s.SaveTask(Task{Title: " "}); err == nil {
		t.Fatal("empty task")
	}
}
