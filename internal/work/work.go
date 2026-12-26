// Package work tracks projects, tasks and time, and turns unbilled hours into
// a draft invoice.
package work

import (
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"jarvis/internal/finance"
	"jarvis/internal/store"
)

// Service is the module.
type Service struct {
	DB      *store.DB
	Finance *finance.Service
	Notify  func(title, msg string)
	Now     func() time.Time
}

// New creates the service.
func New(db *store.DB, f *finance.Service) *Service {
	return &Service{DB: db, Finance: f, Now: time.Now}
}

// Error is a problem the user can fix (shown as a 400).
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func bad(f string, a ...any) error { return &Error{fmt.Sprintf(f, a...)} }

func clean(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

func (s *Service) today() string { return s.Now().Format(finance.DateFmt) }

// billed is true while the invoice the time was put on still exists and isn't
// cancelled, so deleting or cancelling an invoice frees its hours again.
const billed = `EXISTS(SELECT 1 FROM fin_invoices i WHERE i.id=t.invoice_id AND i.status<>'cancelled')`

// ---------------------------------------------------------------- projects

// Project is something you work on, usually for a client.
type Project struct {
	ID              int64          `json:"id"`
	Name            string         `json:"name"`
	ClientID        int64          `json:"clientId"`
	ClientName      string         `json:"clientName"`
	Rate            finance.Amount `json:"rate"` // per hour
	Currency        string         `json:"currency"`
	Archived        bool           `json:"archived"`
	Seconds         int64          `json:"seconds"`
	UnbilledSeconds int64          `json:"unbilledSeconds"`
	Unbilled        finance.Amount `json:"unbilled"`
	OpenTasks       int            `json:"openTasks"`
	LastDay         string         `json:"lastDay"`
}

func value(seconds, rate int64) int64 {
	return int64(math.Round(float64(seconds) / 3600 * float64(rate)))
}

// Projects lists projects, active ones first.
func (s *Service) Projects() ([]Project, error) {
	rows, err := s.DB.Query(`SELECT p.id,p.name,p.client_id,p.client_name,p.rate_minor,p.currency,p.archived,
		COALESCE((SELECT SUM(t.seconds) FROM work_time t WHERE t.project_id=p.id),0),
		COALESCE((SELECT SUM(t.seconds) FROM work_time t WHERE t.project_id=p.id AND t.billable=1 AND t.ended_at IS NOT NULL AND NOT ` + billed + `),0),
		(SELECT COUNT(*) FROM work_tasks k WHERE k.project_id=p.id AND k.done_at IS NULL),
		COALESCE((SELECT MAX(t.day) FROM work_time t WHERE t.project_id=p.id),'')
		FROM work_projects p ORDER BY p.archived, p.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		var p Project
		var rate int64
		var arch int
		if err := rows.Scan(&p.ID, &p.Name, &p.ClientID, &p.ClientName, &rate, &p.Currency, &arch, &p.Seconds, &p.UnbilledSeconds, &p.OpenTasks, &p.LastDay); err != nil {
			return nil, err
		}
		p.Rate, p.Archived, p.Unbilled = finance.Amount(rate), arch == 1, finance.Amount(value(p.UnbilledSeconds, rate))
		out = append(out, p)
	}
	return out, rows.Err()
}

// Project loads one.
func (s *Service) Project(id int64) (*Project, error) {
	list, err := s.Projects()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, bad("project not found")
}

// FindProject finds an active project by (part of) its name or client.
func (s *Service) FindProject(q string) *Project {
	q = strings.ToLower(strings.TrimSpace(q))
	list, _ := s.Projects()
	var part *Project
	for i, p := range list {
		if p.Archived || q == "" {
			continue
		}
		n := strings.ToLower(p.Name)
		if n == q {
			return &list[i]
		}
		if part == nil && (strings.Contains(n, q) || strings.Contains(strings.ToLower(p.ClientName), q)) {
			part = &list[i]
		}
	}
	return part
}

// SaveProject creates or updates a project.
func (s *Service) SaveProject(p Project) (*Project, error) {
	p.Name, p.ClientName = clean(p.Name, 120), clean(p.ClientName, 160)
	if p.Name == "" {
		return nil, bad("give the project a name")
	}
	if p.Rate < 0 {
		return nil, bad("the hourly rate can't be negative")
	}
	if p.Currency == "" {
		p.Currency = finance.USD
	}
	if !finance.ValidCurrency(p.Currency) {
		return nil, bad("choose a currency")
	}
	var clash int64
	s.DB.QueryRow(`SELECT id FROM work_projects WHERE name=? COLLATE NOCASE AND id<>?`, p.Name, p.ID).Scan(&clash)
	if clash > 0 {
		return nil, bad("there is already a project called %q", p.Name)
	}
	now := store.Now()
	if p.ID == 0 {
		r, err := s.DB.Exec(`INSERT INTO work_projects(name,client_id,client_name,rate_minor,currency,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			p.Name, p.ClientID, p.ClientName, int64(p.Rate), p.Currency, now, now)
		if err != nil {
			return nil, err
		}
		p.ID, _ = r.LastInsertId()
	} else if _, err := s.DB.Exec(`UPDATE work_projects SET name=?,client_id=?,client_name=?,rate_minor=?,currency=?,archived=?,updated_at=? WHERE id=?`,
		p.Name, p.ClientID, p.ClientName, int64(p.Rate), p.Currency, store.BoolInt(p.Archived), now, p.ID); err != nil {
		return nil, err
	}
	return s.Project(p.ID)
}

// DeleteProject removes a project without recorded time; one with time can
// only be archived, so hours are never lost by accident.
func (s *Service) DeleteProject(id int64) error {
	p, err := s.Project(id)
	if err != nil {
		return err
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM work_time WHERE project_id=?`, id).Scan(&n)
	if n > 0 {
		return bad("%q has recorded time. Archive it instead", p.Name)
	}
	_, err = s.DB.Exec(`DELETE FROM work_projects WHERE id=?`, id)
	return err
}

// ---------------------------------------------------------------- tasks

// Task is a to-do, optionally with a due date and project.
type Task struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Notes       string `json:"notes"`
	ProjectID   int64  `json:"projectId"`
	ProjectName string `json:"projectName"`
	DueDate     string `json:"dueDate"`
	Priority    int    `json:"priority"` // 0 normal, 1 high
	Done        bool   `json:"done"`
	DoneAt      string `json:"doneAt,omitempty"`
	Overdue     bool   `json:"overdue"`
	CreatedAt   string `json:"createdAt"`
}

// Tasks lists open tasks (soonest first) or the most recently finished ones.
func (s *Service) Tasks(done bool, limit int) ([]Task, error) {
	if limit <= 0 {
		limit = 500
	}
	where, order := `k.done_at IS NULL`, `CASE WHEN k.due_date='' THEN 1 ELSE 0 END, k.due_date, k.priority DESC, k.id`
	if done {
		where, order = `k.done_at IS NOT NULL`, `k.done_at DESC`
	}
	rows, err := s.DB.Query(`SELECT k.id,k.title,k.notes,COALESCE(k.project_id,0),COALESCE(p.name,''),k.due_date,k.priority,COALESCE(k.done_at,''),k.created_at
		FROM work_tasks k LEFT JOIN work_projects p ON p.id=k.project_id WHERE `+where+` ORDER BY `+order+` LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, today := []Task{}, s.today()
	for rows.Next() {
		var t Task
		if err := rows.Scan(&t.ID, &t.Title, &t.Notes, &t.ProjectID, &t.ProjectName, &t.DueDate, &t.Priority, &t.DoneAt, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.Done = t.DoneAt != ""
		t.Overdue = !t.Done && t.DueDate != "" && t.DueDate < today
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveTask creates or updates a task.
func (s *Service) SaveTask(t Task) (int64, error) {
	t.Title, t.Notes = clean(t.Title, 300), clean(t.Notes, 5000)
	if t.Title == "" {
		return 0, bad("write what needs doing")
	}
	if t.DueDate != "" {
		if _, err := finance.ParseDate(t.DueDate); err != nil {
			return 0, err
		}
	}
	var proj any
	if t.ProjectID > 0 {
		if _, err := s.Project(t.ProjectID); err != nil {
			return 0, err
		}
		proj = t.ProjectID
	}
	now := store.Now()
	if t.ID == 0 {
		r, err := s.DB.Exec(`INSERT INTO work_tasks(title,notes,project_id,due_date,priority,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, t.Title, t.Notes, proj, t.DueDate, t.Priority, now, now)
		if err != nil {
			return 0, err
		}
		return r.LastInsertId()
	}
	r, err := s.DB.Exec(`UPDATE work_tasks SET title=?,notes=?,project_id=?,reminded_on=CASE WHEN due_date=? THEN reminded_on ELSE '' END,due_date=?,priority=?,updated_at=? WHERE id=?`,
		t.Title, t.Notes, proj, t.DueDate, t.DueDate, t.Priority, now, t.ID)
	if err != nil {
		return 0, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return 0, bad("task not found")
	}
	return t.ID, nil
}

// SetTaskDone finishes or reopens a task.
func (s *Service) SetTaskDone(id int64, done bool) error {
	var at any
	if done {
		at = store.Now()
	}
	_, err := s.DB.Exec(`UPDATE work_tasks SET done_at=?, updated_at=? WHERE id=?`, at, store.Now(), id)
	return err
}

// DeleteTask removes a task (recorded time stays with the project).
func (s *Service) DeleteTask(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM work_tasks WHERE id=?`, id)
	return err
}

// ---------------------------------------------------------------- time

// Entry is one stretch of recorded work.
type Entry struct {
	ID            int64  `json:"id"`
	ProjectID     int64  `json:"projectId"`
	ProjectName   string `json:"projectName"`
	TaskID        int64  `json:"taskId"`
	Note          string `json:"note"`
	Day           string `json:"day"`
	StartedAt     string `json:"startedAt"`
	Seconds       int64  `json:"seconds"`
	Running       bool   `json:"running"`
	Billable      bool   `json:"billable"`
	Billed        bool   `json:"billed"`
	InvoiceID     int64  `json:"invoiceId,omitempty"`
	InvoiceNumber string `json:"invoiceNumber,omitempty"`
}

const entrySelect = `SELECT t.id,t.project_id,p.name,COALESCE(t.task_id,0),t.note,t.day,t.started_at,t.ended_at IS NULL,t.seconds,t.billable,` + billed + `,
	COALESCE((SELECT i.id FROM fin_invoices i WHERE i.id=t.invoice_id),0),COALESCE((SELECT i.number FROM fin_invoices i WHERE i.id=t.invoice_id),'')
	FROM work_time t JOIN work_projects p ON p.id=t.project_id`

func (s *Service) scanEntries(where string, args ...any) ([]Entry, error) {
	rows, err := s.DB.Query(entrySelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.ProjectID, &e.ProjectName, &e.TaskID, &e.Note, &e.Day, &e.StartedAt, &e.Running, &e.Seconds, &e.Billable, &e.Billed, &e.InvoiceID, &e.InvoiceNumber); err != nil {
			return nil, err
		}
		if e.Running {
			e.Seconds = s.elapsed(e.StartedAt)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) elapsed(started string) int64 {
	return max(int64(s.Now().Sub(store.ParseTime(started)).Seconds()), 0)
}

// Entries lists recorded time, newest first.
func (s *Service) Entries(from, to string, projectID int64) ([]Entry, error) {
	w, args := ` WHERE 1=1`, []any{}
	if from != "" {
		w, args = w+` AND t.day>=?`, append(args, from)
	}
	if to != "" {
		w, args = w+` AND t.day<=?`, append(args, to)
	}
	if projectID > 0 {
		w, args = w+` AND t.project_id=?`, append(args, projectID)
	}
	return s.scanEntries(w+` ORDER BY t.day DESC, t.started_at DESC LIMIT 2000`, args...)
}

// Running returns the active timer, or nil.
func (s *Service) Running() *Entry {
	list, err := s.scanEntries(` WHERE t.ended_at IS NULL`)
	if err != nil || len(list) == 0 {
		return nil
	}
	return &list[0]
}

// Start starts a timer. Only one runs at a time: a running one is stopped.
func (s *Service) Start(projectID, taskID int64, note string) (*Entry, error) {
	p, err := s.Project(projectID)
	if err != nil {
		return nil, bad("choose a project")
	}
	if p.Archived {
		return nil, bad("%q is archived", p.Name)
	}
	if _, err := s.Stop(); err != nil {
		return nil, err
	}
	var task any
	if taskID > 0 {
		task = taskID
	}
	if _, err := s.DB.Exec(`INSERT INTO work_time(project_id,task_id,note,day,started_at,billable) VALUES(?,?,?,?,?,?)`,
		projectID, task, clean(note, 300), s.today(), store.FormatTime(s.Now()), store.BoolInt(p.Rate > 0)); err != nil {
		return nil, err
	}
	return s.Running(), nil
}

// Stop stops the running timer (nil when none is running).
func (s *Service) Stop() (*Entry, error) {
	e := s.Running()
	if e == nil {
		return nil, nil
	}
	_, err := s.DB.Exec(`UPDATE work_time SET ended_at=?, seconds=? WHERE id=? AND ended_at IS NULL`, store.FormatTime(s.Now()), e.Seconds, e.ID)
	e.Running = false
	return e, err
}

// SaveEntry adds or corrects time by hand.
func (s *Service) SaveEntry(e Entry) error {
	if _, err := s.Project(e.ProjectID); err != nil {
		return bad("choose a project")
	}
	if e.Seconds <= 0 || e.Seconds > 24*3600 {
		return bad("enter a time between one minute and 24 hours")
	}
	if e.Day == "" {
		e.Day = s.today()
	}
	d, err := finance.ParseDate(e.Day)
	if err != nil {
		return err
	}
	if e.ID == 0 {
		at := store.FormatTime(time.Date(d.Year(), d.Month(), d.Day(), 9, 0, 0, 0, time.Local))
		_, err := s.DB.Exec(`INSERT INTO work_time(project_id,note,day,started_at,ended_at,seconds,billable) VALUES(?,?,?,?,?,?,?)`,
			e.ProjectID, clean(e.Note, 300), e.Day, at, at, e.Seconds, store.BoolInt(e.Billable))
		return err
	}
	if err := s.editable(e.ID); err != nil {
		return err
	}
	_, err = s.DB.Exec(`UPDATE work_time SET project_id=?,note=?,day=?,seconds=?,billable=? WHERE id=? AND ended_at IS NOT NULL`,
		e.ProjectID, clean(e.Note, 300), e.Day, e.Seconds, store.BoolInt(e.Billable), e.ID)
	return err
}

func (s *Service) editable(id int64) error {
	list, err := s.scanEntries(` WHERE t.id=?`, id)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return bad("time entry not found")
	}
	if list[0].Billed {
		return bad("this time is on invoice %s. Delete or cancel the invoice first", list[0].InvoiceNumber)
	}
	return nil
}

// DeleteEntry removes unbilled time.
func (s *Service) DeleteEntry(id int64) error {
	if err := s.editable(id); err != nil {
		return err
	}
	_, err := s.DB.Exec(`DELETE FROM work_time WHERE id=?`, id)
	return err
}

// ---------------------------------------------------------------- invoicing

// Bill turns a project's unbilled hours into a draft invoice, one line per
// note, and marks the time so it can't be billed twice.
func (s *Service) Bill(projectID int64) (*finance.Invoice, error) {
	p, err := s.Project(projectID)
	if err != nil {
		return nil, err
	}
	if p.Rate <= 0 {
		return nil, bad("set an hourly rate for %q first", p.Name)
	}
	if p.ClientName == "" && p.ClientID == 0 {
		return nil, bad("choose a client for %q first", p.Name)
	}
	list, err := s.scanEntries(` WHERE t.project_id=? AND t.billable=1 AND t.ended_at IS NOT NULL AND t.seconds>0 AND NOT `+billed+` ORDER BY t.day, t.id`, projectID)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, bad("%q has no unbilled time", p.Name)
	}
	type group struct {
		secs  int64
		order int
	}
	groups, ids := map[string]*group{}, []any{}
	for _, e := range list {
		k := e.Note
		if k == "" {
			k = p.Name
		}
		if groups[k] == nil {
			groups[k] = &group{order: len(groups)}
		}
		groups[k].secs += e.Seconds
		ids = append(ids, e.ID)
	}
	names := make([]string, 0, len(groups))
	for k := range groups {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool { return groups[names[i]].order < groups[names[j]].order })
	in := finance.InvoiceInput{CustomerID: p.ClientID, CustomerName: p.ClientName, Currency: p.Currency}
	st := s.Finance.Settings()
	in.TaxLabel, in.TaxRate, in.TaxFixed, in.TaxMode = st.DefaultTaxLabel, st.DefaultTaxRate, st.DefaultTaxFixed, st.DefaultTaxMode
	in.TaxGrossUp = st.DefaultTaxMode == finance.TaxGateway
	for _, n := range names {
		// hundredths of an hour, never less than 0.01
		h := max(int64(math.Round(float64(groups[n].secs)/36)), 1)
		in.Lines = append(in.Lines, finance.LineInput{Description: n + " (hours)", Qty: fmt.Sprintf("%d.%02d", h/100, h%100), UnitPrice: p.Rate})
	}
	inv, err := s.Finance.SaveInvoice(in)
	if err != nil {
		return nil, err
	}
	err = s.DB.Tx(func(tx *sql.Tx) error {
		q := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		_, err := tx.Exec(`UPDATE work_time SET invoice_id=? WHERE id IN (`+q+`)`, append([]any{inv.ID}, ids...)...)
		return err
	})
	if err != nil {
		s.Finance.DeleteInvoice(inv.ID, false)
		return nil, fmt.Errorf("couldn't mark the time as billed, so no invoice was made: %w", err)
	}
	return inv, nil
}

// ---------------------------------------------------------------- overview

// Overview is what the dashboard and the Work page show first.
type Overview struct {
	Running    *Entry           `json:"running"`
	TodaySecs  int64            `json:"todaySeconds"`
	WeekSecs   int64            `json:"weekSeconds"`
	Days       []DaySum         `json:"days"` // last 14 days
	OpenTasks  int              `json:"openTasks"`
	DueTasks   []Task           `json:"dueTasks"` // overdue, today and the next 7 days
	Unbilled   map[string]int64 `json:"unbilled"` // by currency, minor units
	UnbilledSc int64            `json:"unbilledSeconds"`
}

// DaySum is the time recorded on one day.
type DaySum struct {
	Day     string `json:"day"`
	Seconds int64  `json:"seconds"`
}

// WeekStart returns the Monday of t's week.
func WeekStart(t time.Time) time.Time {
	return t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7))
}

// Overview collects the current state.
func (s *Service) Overview() (*Overview, error) {
	now := s.Now()
	o := &Overview{Running: s.Running(), Days: []DaySum{}, DueTasks: []Task{}, Unbilled: map[string]int64{}}
	from := now.AddDate(0, 0, -13).Format(finance.DateFmt)
	sums := map[string]int64{}
	list, err := s.Entries(from, "", 0)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		sums[e.Day] += e.Seconds
	}
	week := WeekStart(now).Format(finance.DateFmt)
	for i := 13; i >= 0; i-- {
		d := now.AddDate(0, 0, -i).Format(finance.DateFmt)
		o.Days = append(o.Days, DaySum{d, sums[d]})
		if d >= week {
			o.WeekSecs += sums[d]
		}
	}
	o.TodaySecs = sums[s.today()]
	tasks, err := s.Tasks(false, 0)
	if err != nil {
		return nil, err
	}
	o.OpenTasks = len(tasks)
	soon := now.AddDate(0, 0, 7).Format(finance.DateFmt)
	for _, t := range tasks {
		if t.DueDate != "" && t.DueDate <= soon {
			o.DueTasks = append(o.DueTasks, t)
		}
	}
	ps, err := s.Projects()
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if p.Unbilled > 0 {
			o.Unbilled[p.Currency] += int64(p.Unbilled)
			o.UnbilledSc += p.UnbilledSeconds
		}
	}
	return o, nil
}

// Tick sends one reminder per task on its due date (from 8 am).
func (s *Service) Tick() {
	if s.Notify == nil || s.Now().Hour() < 8 {
		return
	}
	tasks, err := s.Tasks(false, 0)
	if err != nil {
		return
	}
	today := s.today()
	var names []string
	for _, t := range tasks {
		if t.DueDate == "" || t.DueDate > today {
			continue
		}
		r, err := s.DB.Exec(`UPDATE work_tasks SET reminded_on=? WHERE id=? AND reminded_on=''`, today, t.ID)
		if err != nil {
			continue
		}
		if n, _ := r.RowsAffected(); n > 0 {
			names = append(names, t.Title)
		}
	}
	if len(names) == 0 {
		return
	}
	msg := strings.Join(names[:min(len(names), 4)], "\n")
	if len(names) > 4 {
		msg += fmt.Sprintf("\nand %d more", len(names)-4)
	}
	s.Notify("Jarvis · Tasks due", msg)
}
