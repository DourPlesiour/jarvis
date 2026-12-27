// Package insights turns readings from every module into one health score and
// a short, ordered list of things worth doing. Pure logic: no I/O.
package insights

import (
	"fmt"
	"sort"
	"time"

	"jarvis/internal/winx"
)

// Drive is the state of one fixed drive.
type Drive struct {
	Name     string
	Total    uint64
	Free     uint64
	System   bool
	DaysLeft int // -1 = not filling up
	FullOn   string
}

// Input is what the modules reported. Zero values mean "not known".
type Input struct {
	Now             time.Time
	Drives          []Drive
	MemLoad         float64 // percent
	UptimeDays      int
	StartupEnabled  int
	DBHealthy       bool
	LastBackup      time.Time
	CleanupBytes    int64
	CleanupAt       time.Time
	RecycleBytes    int64
	QuarantineBytes int64
	SafetyLock      bool
	FinanceOpen     bool // finance isn't locked with a PIN: money items may be shown
	OverdueInvoices int
	OverdueText     string
	OverdueBills    int
	BudgetsOver     int
	CashNegativeOn  string
	UnbilledText    string
	OverdueTasks    int
	TimerHours      float64
}

// Part is one part of the score.
type Part struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Score  int    `json:"score"`
	Max    int    `json:"max"`
	Detail string `json:"detail"`
}

// Action is something worth doing.
type Action struct {
	Key    string `json:"key"`
	Level  string `json:"level"` // bad | warning | info
	Icon   string `json:"icon"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Button string `json:"button"`
	Page   string `json:"page"`
	Area   string `json:"area"` // pc | money | work
	rank   int
}

// Report is the result.
type Report struct {
	Score   int      `json:"score"`
	Grade   string   `json:"grade"`
	Parts   []Part   `json:"parts"`
	Actions []Action `json:"actions"`
}

func size(n uint64) string {
	switch {
	case n >= 1<<40:
		return fmt.Sprintf("%.1f TB", float64(n)/(1<<40))
	case n >= 1<<30:
		return fmt.Sprintf("%.0f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Evaluate scores the PC (money and work never change the PC score) and lists
// what to do, most urgent first.
func Evaluate(in Input) Report {
	r := Report{Actions: []Action{}}
	add := func(rank int, a Action) {
		if a.Area == "" || a.Area == "pc" {
			a.Title, a.Detail = winx.Local(a.Title), winx.Local(a.Detail)
		}
		a.rank = rank
		if a.Area == "" {
			a.Area = "pc"
		}
		r.Actions = append(r.Actions, a)
	}
	part := func(key, label string, score, max int, detail string) {
		r.Parts = append(r.Parts, Part{key, label, score, max, detail})
	}

	// storage: 40 points, set by the worst drive
	score, detail := 40, "Every drive has room"
	for _, d := range in.Drives {
		if d.Total == 0 {
			continue
		}
		freePct := float64(d.Free) * 100 / float64(d.Total)
		s := 40
		switch {
		case freePct < 3 || d.System && d.Free < 5<<30:
			s = 5
		case freePct < 7 || d.System && d.Free < 15<<30:
			s = 16
		case freePct < 12:
			s = 27
		case freePct < 20:
			s = 35
		}
		if d.DaysLeft >= 0 && d.DaysLeft <= 30 {
			s = min(s, 22)
		}
		if s < score {
			score, detail = s, fmt.Sprintf("%s has %s free (%.0f%%)", d.Name, size(d.Free), freePct)
		}
		if s <= 27 {
			level, rank := "warning", 30
			if s <= 16 {
				level, rank = "bad", 5
			}
			txt := fmt.Sprintf("%s free of %s.", size(d.Free), size(d.Total))
			if d.DaysLeft >= 0 && d.DaysLeft <= 180 {
				txt += fmt.Sprintf(" At the current pace it is full in about %s.", plural(d.DaysLeft, "day", "days"))
			}
			add(rank, Action{Key: "drive-" + d.Name, Level: level, Icon: "hard-drive", Title: "Drive " + d.Name + " is running out of space", Detail: txt, Button: "See what's big", Page: "storage"})
		} else if d.DaysLeft >= 0 && d.DaysLeft <= 60 {
			add(28, Action{Key: "fill-" + d.Name, Level: "warning", Icon: "trending-up", Title: fmt.Sprintf("Drive %s will be full around %s", d.Name, d.FullOn),
				Detail: fmt.Sprintf("Based on how fast it has been filling: about %s left.", plural(d.DaysLeft, "day", "days")), Button: "See what's big", Page: "storage"})
		}
	}
	part("storage", "Storage", score, 40, detail)

	// protection: 30 points
	score, detail = 30, "Data healthy and backed up"
	switch {
	case !in.DBHealthy:
		score, detail = 0, "Jarvis's database is damaged"
		add(1, Action{Key: "db", Level: "bad", Icon: "octagon-x", Title: "Jarvis's database needs repair", Detail: "The integrity check failed. Restore the latest backup.", Button: "Restore", Page: "backup"})
	case in.LastBackup.IsZero():
		score, detail = 14, "No backup yet"
		add(20, Action{Key: "backup", Level: "warning", Icon: "archive", Title: "Make your first backup", Detail: "Finance, work and history live only on this PC until you do.", Button: "Back up", Page: "backup"})
	default:
		if days := int(in.Now.Sub(in.LastBackup).Hours() / 24); days > 14 {
			score, detail = 20, fmt.Sprintf("Last backup %d days ago", days)
			add(22, Action{Key: "backup", Level: "warning", Icon: "archive", Title: "Backup is getting old", Detail: fmt.Sprintf("The last one is %d days old.", days), Button: "Back up", Page: "backup"})
		}
	}
	if !in.SafetyLock {
		score = max(score-5, 0)
		add(25, Action{Key: "lock", Level: "warning", Icon: "lock-open", Title: "Safety Lock is off", Detail: "Windows and program files have less protection until Jarvis restarts.", Button: "Safety Guard", Page: "safety"})
	}
	part("protection", "Protection", score, 30, detail)

	// speed: 20 points
	score, detail = 20, "Plenty of memory"
	if in.MemLoad >= 92 {
		score, detail = 7, fmt.Sprintf("Memory is %.0f%% full", in.MemLoad)
		add(12, Action{Key: "memory", Level: "bad", Icon: "activity", Title: "Memory is almost full", Detail: fmt.Sprintf("%.0f%% is in use, so programs slow down.", in.MemLoad), Button: "See what's using it", Page: "monitor"})
	} else if in.MemLoad >= 82 {
		score, detail = 14, fmt.Sprintf("Memory is %.0f%% used", in.MemLoad)
	}
	if in.StartupEnabled > 12 {
		score = max(score-4, 0)
		add(45, Action{Key: "startup", Level: "info", Icon: "rocket", Title: fmt.Sprintf("%d programs start with Windows", in.StartupEnabled), Detail: "Turning off the ones you don't need makes sign-in faster.", Button: "Review", Page: "startup"})
	}
	if in.UptimeDays >= 14 {
		score = max(score-3, 0)
		add(50, Action{Key: "restart", Level: "info", Icon: "refresh-cw", Title: "Restart Windows when convenient", Detail: fmt.Sprintf("It has been running for %d days. Updates and drivers settle after a restart.", in.UptimeDays)})
	}
	part("speed", "Speed", score, 20, detail)

	// tidiness: 10 points
	score, detail = 10, "Nothing much to clean"
	junk := in.CleanupBytes + in.RecycleBytes
	switch {
	case junk > 20<<30:
		score = 3
	case junk > 5<<30:
		score = 6
	case junk > 1<<30:
		score = 8
	}
	if score < 10 {
		detail = size(uint64(junk)) + " can be cleaned"
	}
	if in.CleanupAt.IsZero() {
		score, detail = min(score, 7), "No cleanup scan yet"
		add(40, Action{Key: "scan", Level: "info", Icon: "sparkles", Title: "Run your first cleanup scan", Detail: "It only looks. Nothing moves until you review and confirm.", Button: "Scan", Page: "cleanup"})
	} else if in.CleanupBytes > 1<<30 {
		add(35, Action{Key: "clean", Level: "info", Icon: "sparkles", Title: "Free up " + size(uint64(in.CleanupBytes)), Detail: "Found by your last cleanup scan.", Button: "Review", Page: "cleanup"})
	}
	if in.RecycleBytes > 5<<30 {
		add(42, Action{Key: "bin", Level: "info", Icon: "trash-2", Title: "Recycle Bin holds " + size(uint64(in.RecycleBytes)), Detail: "The space is freed only when you empty it.", Button: "Open", Page: "cleanup"})
	}
	part("tidiness", "Tidiness", score, 10, detail)

	// money and work: reminders only
	if in.FinanceOpen {
		if in.CashNegativeOn != "" {
			add(8, Action{Key: "cash", Area: "money", Level: "bad", Icon: "trending-up", Title: "Cash may run out around " + in.CashNegativeOn, Detail: "From balances, scheduled bills, unpaid invoices and your usual spending.", Button: "See forecast", Page: "finance"})
		}
		if in.OverdueInvoices > 0 {
			add(10, Action{Key: "invoices", Area: "money", Level: "warning", Icon: "receipt", Title: plural(in.OverdueInvoices, "invoice is", "invoices are") + " overdue", Detail: in.OverdueText, Button: "Chase", Page: "finance/invoices"})
		}
		if in.OverdueBills > 0 {
			add(11, Action{Key: "bills", Area: "money", Level: "warning", Icon: "file-text", Title: plural(in.OverdueBills, "bill is", "bills are") + " past due", Button: "Pay", Page: "finance/bills"})
		}
		if in.BudgetsOver > 0 {
			add(32, Action{Key: "budgets", Area: "money", Level: "warning", Icon: "banknote", Title: plural(in.BudgetsOver, "budget is", "budgets are") + " over the limit", Button: "Budgets", Page: "finance/planning"})
		}
		if in.UnbilledText != "" {
			add(34, Action{Key: "unbilled", Area: "money", Level: "info", Icon: "clock", Title: "Unbilled work: " + in.UnbilledText, Detail: "One click turns the hours into a draft invoice.", Button: "Bill it", Page: "work"})
		}
	}
	if in.OverdueTasks > 0 {
		add(14, Action{Key: "tasks", Area: "work", Level: "warning", Icon: "calendar-clock", Title: plural(in.OverdueTasks, "task is", "tasks are") + " overdue", Button: "Open", Page: "work"})
	}
	if in.TimerHours >= 10 {
		add(9, Action{Key: "timer", Area: "work", Level: "warning", Icon: "clock", Title: fmt.Sprintf("Timer has been running for %.0f hours", in.TimerHours), Detail: "Did you forget to stop it? You can correct the time afterwards.", Button: "Open", Page: "work"})
	}

	for _, p := range r.Parts {
		r.Score += p.Score
	}
	switch {
	case r.Score >= 90:
		r.Grade = "Excellent"
	case r.Score >= 75:
		r.Grade = "Good"
	case r.Score >= 55:
		r.Grade = "Needs attention"
	default:
		r.Grade = "Act now"
	}
	sort.SliceStable(r.Actions, func(i, j int) bool { return r.Actions[i].rank < r.Actions[j].rank })
	return r
}
