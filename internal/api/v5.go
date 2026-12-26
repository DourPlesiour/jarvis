package api

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"jarvis/internal/assistant"
	"jarvis/internal/cleanup"
	"jarvis/internal/finance"
	"jarvis/internal/insights"
	"jarvis/internal/monitor"
	"jarvis/internal/startup"
	"jarvis/internal/storage"
	"jarvis/internal/store"
	"jarvis/internal/winx"
	"jarvis/internal/work"
)

// v5Routes registers the health score, Live Monitor, Work, money insights,
// the network log and Ask Jarvis.
func (s *Server) v5Routes(mux *http.ServeMux) {
	mon := &monitor.Monitor{WindowsDir: s.A.Sys.SystemRoot}
	H := func(pattern string, fn ctxHandler) { mux.HandleFunc(pattern, s.h(fn)) }
	F := func(pattern string, fn finHandler) { mux.HandleFunc(pattern, s.fh(false, fn)) }

	H("GET /api/insights", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.insights(), nil })
	H("GET /api/monitor", func(w http.ResponseWriter, r *http.Request) (any, error) { return mon.Read() })
	H("POST /api/monitor/end", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path string }
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		n, err := mon.End(b.Path)
		if err != nil {
			return nil, bad("%v", err)
		}
		s.A.Log.Printf("monitor: ended %d process(es) of %s at the user's request", n, b.Path)
		return map[string]int{"ended": n}, nil
	})
	H("GET /api/privacy/log", func(w http.ResponseWriter, r *http.Request) (any, error) {
		rows, err := s.A.DB.Query(`SELECT at,host,purpose,sent,result FROM net_log ORDER BY id DESC LIMIT 100`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []map[string]string{}
		for rows.Next() {
			var at, host, purpose, sent, result string
			rows.Scan(&at, &host, &purpose, &sent, &result)
			out = append(out, map[string]string{"at": at, "host": host, "purpose": purpose, "sent": sent, "result": result})
		}
		return out, rows.Err()
	})
	H("GET /api/ask", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.ask(qs(r, "q"), mon) })

	// ---- money
	F("GET /api/finance/forecast", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.A.Finance.Forecast(qs(r, "env"), qs(r, "currency"), int(qi(r, "days")))
	})
	F("GET /api/finance/insights", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.A.Finance.Insights(qs(r, "env"), qs(r, "currency"))
	})
	F("GET /api/finance/suggest", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.A.Finance.Suggest(qs(r, "kind"), qs(r, "title"), qs(r, "env"), qs(r, "currency"))
	})

	// ---- work
	wk := func() *work.Service { return s.A.Work }
	H("GET /api/work", func(w http.ResponseWriter, r *http.Request) (any, error) { return wk().Overview() })
	H("GET /api/work/projects", func(w http.ResponseWriter, r *http.Request) (any, error) { return wk().Projects() })
	H("POST /api/work/projects", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var p work.Project
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		return wk().SaveProject(p)
	})
	H("DELETE /api/work/projects/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, wk().DeleteProject(idParam(r))
	})
	F("POST /api/work/projects/{id}/bill", func(w http.ResponseWriter, r *http.Request) (any, error) { return wk().Bill(idParam(r)) })
	H("GET /api/work/tasks", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return wk().Tasks(qs(r, "done") == "1", int(qi(r, "limit")))
	})
	H("POST /api/work/tasks", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var t work.Task
		if err := decode(r, &t); err != nil {
			return nil, err
		}
		id, err := wk().SaveTask(t)
		return map[string]int64{"id": id}, err
	})
	H("POST /api/work/tasks/{id}/done", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Done bool }
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		return nil, wk().SetTaskDone(idParam(r), b.Done)
	})
	H("DELETE /api/work/tasks/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, wk().DeleteTask(idParam(r)) })
	H("GET /api/work/time", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return wk().Entries(qs(r, "from"), qs(r, "to"), qi(r, "project"))
	})
	H("POST /api/work/time", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var e work.Entry
		if err := decode(r, &e); err != nil {
			return nil, err
		}
		return nil, wk().SaveEntry(e)
	})
	H("DELETE /api/work/time/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, wk().DeleteEntry(idParam(r)) })
	H("POST /api/work/timer/start", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			ProjectID, TaskID int64
			Note              string
		}
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		return wk().Start(b.ProjectID, b.TaskID, b.Note)
	})
	H("POST /api/work/timer/stop", func(w http.ResponseWriter, r *http.Request) (any, error) {
		e, err := wk().Stop()
		return map[string]any{"entry": e}, err
	})
}

// insights gathers the readings for the health score.
func (s *Server) insights() insights.Report {
	a := s.A
	in := insights.Input{Now: time.Now(), DBHealthy: true, SafetyLock: a.Settings.Get().SafetyLock}
	for _, d := range a.Storage.Drives(a.Settings.Get().StorageSnapshotHrs) {
		if d.Ready && d.Type == "fixed" {
			in.Drives = append(in.Drives, insights.Drive{Name: strings.TrimRight(d.Root, `\`), Total: d.Total, Free: d.Free, System: d.System, DaysLeft: d.Forecast.DaysLeft, FullOn: d.Forecast.FullOn})
		}
	}
	sys := winx.GetSystemInfo()
	in.MemLoad, in.UptimeDays = float64(sys.MemLoad), int(sys.UptimeSec/86400)
	for _, it := range startup.List() {
		if it.Enabled {
			in.StartupEnabled++
		}
	}
	if res, err := a.DB.IntegrityCheck(); err != nil || res != "ok" {
		in.DBHealthy = false
	}
	if b, err := a.Backup.List(); err == nil && len(b) > 0 {
		in.LastBackup = store.ParseTime(b[0].CreatedAt)
	}
	var sum struct {
		FinishedAt string `json:"finishedAt"`
		Summaries  []struct {
			Category string `json:"category"`
			Savings  int64  `json:"savings"`
		} `json:"summaries"`
	}
	if found, _ := a.DB.GetSetting("cleanup.lastSummary", &sum); found {
		in.CleanupAt = store.ParseTime(sum.FinishedAt)
		for _, x := range sum.Summaries {
			// only what is safe to call junk: not your old or large files
			if x.Category == "temp" || x.Category == "cache" || x.Category == "drivejunk" || x.Category == "duplicates" {
				in.CleanupBytes += x.Savings
			}
		}
	}
	if rb, err := winx.RecycleBinInfo(); err == nil {
		in.RecycleBytes = rb.Bytes
	}
	for _, x := range cleanup.ListQuarantine(a.Settings.Get().QuarantineDir) {
		in.QuarantineBytes += x.Size
	}
	if o, err := a.Work.Overview(); err == nil {
		for _, t := range o.DueTasks {
			if t.Overdue {
				in.OverdueTasks++
			}
		}
		if o.Running != nil {
			in.TimerHours = float64(o.Running.Seconds) / 3600
		}
		in.UnbilledText = moneyMap(o.Unbilled)
	}
	if f := a.Finance; f != nil && f.Unlocked() {
		in.FinanceOpen = true
		owed := map[string]int64{}
		if inv, err := f.Invoices(finance.InvoiceFilter{Status: "overdue"}); err == nil {
			for _, v := range inv {
				in.OverdueInvoices++
				owed[v.Currency] += int64(v.Outstanding)
			}
			in.OverdueText = moneyMap(owed)
		}
		today := f.Today()
		if bills, err := f.Bills(finance.All, "unpaid", ""); err == nil {
			for _, b := range bills {
				if b.DueDate < today {
					in.OverdueBills++
				}
			}
		}
		if bud, err := f.Budgets(finance.All, today); err == nil {
			for _, b := range bud {
				if b.Active && b.State == "over" {
					in.BudgetsOver++
				}
			}
		}
		if fc, err := f.Forecast(finance.All, "", 60); err == nil && fc.Start > 0 {
			in.CashNegativeOn = fc.NegativeOn
		}
	}
	return insights.Evaluate(in)
}

func moneyMap(m map[string]int64) string {
	var parts []string
	for c, v := range m {
		if v != 0 {
			parts = append(parts, finance.FormatMoney(v, c))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, " + ")
}

// ---------------------------------------------------------------- Ask Jarvis

type askRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// askDo is a request the command bar may send after the user presses the
// button. Nothing is changed before that.
type askDo struct {
	Label  string `json:"label"`
	Method string `json:"method"`
	URL    string `json:"url"`
	Body   any    `json:"body"`
	Done   string `json:"done"`
	Page   string `json:"page,omitempty"`
}

// Answer is the reply to a sentence. Kind "" means: not understood, search.
type Answer struct {
	Kind   string   `json:"kind"`
	Icon   string   `json:"icon"`
	Title  string   `json:"title"`
	Detail string   `json:"detail,omitempty"`
	Rows   []askRow `json:"rows,omitempty"`
	Page   string   `json:"page,omitempty"`
	Do     *askDo   `json:"do,omitempty"`
}

func duration(sec int64) string {
	if sec < 3600 {
		return fmt.Sprintf("%d min", sec/60)
	}
	return fmt.Sprintf("%d h %02d min", sec/3600, sec/60%60)
}

func bytesText(n uint64) string {
	if n >= 1<<40 {
		return fmt.Sprintf("%.2f TB", float64(n)/(1<<40))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

func niceDate(d string) string {
	t, err := time.Parse(finance.DateFmt, d)
	if err != nil {
		return d
	}
	return t.Format("Mon 2 Jan 2006")
}

func (s *Server) ask(q string, mon *monitor.Monitor) (*Answer, error) {
	if len(q) > 300 {
		return &Answer{}, nil
	}
	f, wk := s.A.Finance, s.A.Work
	in := assistant.Parse(q, time.Now())
	switch in.Kind {
	case "sum", "balance", "owed", "owe", "forecast", "expense", "income", "unbilled":
		if f == nil || !f.Unlocked() {
			return &Answer{Kind: in.Kind, Icon: "lock", Title: "Finance is locked", Detail: "Unlock it to ask about money.", Page: "finance"}, nil
		}
	}
	env := in.Env
	if env == "" {
		env = finance.All
	}
	cur := func() string { return f.ReportingCurrency(env) }

	switch in.Kind {
	case "calc":
		return &Answer{Kind: "calc", Icon: "calculator", Title: strconv.FormatFloat(math.Round(in.Value*1e6)/1e6, 'f', -1, 64), Detail: q}, nil

	case "convert":
		v, err := finance.ParseAmount(in.Amount)
		if err != nil {
			return &Answer{}, nil
		}
		fx := f.CurrentFX()
		if in.Currency != in.To && !fx.Valid() {
			return &Answer{Kind: "convert", Icon: "coins", Title: "No exchange rates yet", Detail: "Update them under Finance › Settings.", Page: "finance/settings"}, nil
		}
		x, err := fx.Convert(v, in.Currency, in.To)
		if err != nil {
			return nil, bad("%v", err)
		}
		return &Answer{Kind: "convert", Icon: "coins", Title: finance.FormatMoney(x, in.To), Detail: finance.FormatMoney(v, in.Currency) + " at the rate from " + store.ParseTime(fx.AsOf).Local().Format("2 Jan 2006"), Page: "finance/settings"}, nil

	case "sum":
		c := cur()
		sum := func(kind string) (int64, int, error) {
			return f.SumMatching(env, kind, in.Term, in.Period.From, in.Period.To, c)
		}
		about := in.Period.Label
		if in.Term != "" {
			about = "“" + in.Term + "” " + about
		}
		if in.Env != "" {
			about += " · " + in.Env
		}
		if in.Metric == "net" {
			i, n1, err := sum("income")
			if err != nil {
				return nil, err
			}
			e, n2, err := sum("expense")
			if err != nil {
				return nil, err
			}
			return &Answer{Kind: "sum", Icon: "trending-up", Title: finance.FormatMoney(i-e, c) + " net", Detail: about,
				Rows: []askRow{{"Income", finance.FormatMoney(i, c)}, {"Expenses", finance.FormatMoney(e, c)}, {"Entries", strconv.Itoa(n1 + n2)}}, Page: "finance/reports"}, nil
		}
		v, n, err := sum(in.Metric)
		if err != nil {
			return nil, err
		}
		a := &Answer{Kind: "sum", Icon: "arrow-down-left", Title: finance.FormatMoney(v, c) + " received", Page: "finance/transactions?kind=" + in.Metric}
		if in.Metric == "expense" {
			a.Icon, a.Title = "arrow-up-right", finance.FormatMoney(v, c)+" spent"
		}
		a.Detail = fmt.Sprintf("%s · %d entries", about, n)
		if n == 1 {
			a.Detail = about + " · 1 entry"
		}
		return a, nil

	case "balance":
		accs, err := f.Accounts(env, "", false)
		if err != nil {
			return nil, err
		}
		c, fx := cur(), f.CurrentFX()
		var total int64
		a := &Answer{Kind: "balance", Icon: "wallet", Page: "finance/accounts"}
		missing := false
		for _, x := range accs {
			if v, err := fx.Convert(int64(x.Balance), x.Currency, c); err == nil && (fx.Valid() || x.Currency == c) {
				total += v
			} else {
				missing = true
			}
			if len(a.Rows) < 8 {
				a.Rows = append(a.Rows, askRow{x.Name, finance.FormatMoney(int64(x.Balance), x.Currency)})
			}
		}
		a.Title, a.Detail = finance.FormatMoney(total, c), "In all active accounts, at today's rates"
		if missing {
			a.Detail = "Some foreign accounts are left out: no exchange rate yet"
		}
		return a, nil

	case "owed":
		inv, err := f.Invoices(finance.InvoiceFilter{Status: "open"})
		if err != nil {
			return nil, err
		}
		a := &Answer{Kind: "owed", Icon: "receipt", Title: "Nobody owes you money", Page: "finance/invoices?status=open"}
		sums, late := map[string]int64{}, 0
		for _, v := range inv {
			sums[v.Currency] += int64(v.Outstanding)
			due := "due " + niceDate(v.DueDate)
			if v.DueDate < f.Today() {
				late++
				due = "overdue since " + niceDate(v.DueDate)
			}
			if len(a.Rows) < 8 {
				a.Rows = append(a.Rows, askRow{v.CustomerName + " · " + v.Number, finance.FormatMoney(int64(v.Outstanding), v.Currency) + ", " + due})
			}
		}
		if len(inv) > 0 {
			a.Title, a.Detail = moneyMap(sums)+" owed to you", fmt.Sprintf("%d open, %d overdue", len(inv), late)
		}
		return a, nil

	case "owe":
		bills, err := f.Bills(env, "unpaid", "")
		if err != nil {
			return nil, err
		}
		a := &Answer{Kind: "owe", Icon: "file-text", Title: "No unpaid bills", Page: "finance/bills"}
		sums := map[string]int64{}
		for _, b := range bills {
			sums[b.Currency] += int64(b.Outstanding)
			if len(a.Rows) < 8 {
				a.Rows = append(a.Rows, askRow{b.Title, finance.FormatMoney(int64(b.Outstanding), b.Currency) + ", due " + niceDate(b.DueDate)})
			}
		}
		if len(bills) > 0 {
			a.Title = moneyMap(sums) + " to pay"
		}
		return a, nil

	case "forecast":
		fc, err := f.Forecast(env, "", 90)
		if err != nil {
			return nil, err
		}
		a := &Answer{Kind: "forecast", Icon: "trending-up", Title: "Cash stays positive for the next 90 days", Page: "finance",
			Rows: []askRow{{"Now", finance.FormatMoney(fc.Start, fc.Currency)}, {"Lowest", finance.FormatMoney(fc.Lowest, fc.Currency) + " on " + niceDate(fc.LowestOn)}, {"In 90 days", finance.FormatMoney(fc.End, fc.Currency)}}}
		if fc.NegativeOn != "" {
			a.Title = "Cash may run out around " + niceDate(fc.NegativeOn)
		} else if fc.Start < 0 {
			a.Title = "Your accounts are below zero now"
		}
		a.Detail = "Balances, unpaid invoices, bills, recurring items and your usual spending"
		return a, nil

	case "unbilled", "hours":
		o, err := wk.Overview()
		if err != nil {
			return nil, err
		}
		a := &Answer{Kind: in.Kind, Icon: "clock", Page: "work"}
		if in.Kind == "hours" {
			from, to, label := in.Period.From, in.Period.To, in.Period.Label
			if from == "" {
				from, to, label = work.WeekStart(time.Now()).Format(finance.DateFmt), "", "this week"
			}
			list, err := wk.Entries(from, to, 0)
			if err != nil {
				return nil, err
			}
			var total int64
			for _, e := range list {
				total += e.Seconds
			}
			a.Title, a.Detail = duration(total)+" worked", label
			return a, nil
		}
		a.Title = "Nothing to bill"
		if t := moneyMap(o.Unbilled); t != "" {
			a.Title, a.Detail = t+" not billed yet", duration(o.UnbilledSc)+" of work"
		}
		return a, nil

	case "expense", "income":
		if _, err := finance.ParseAmount(in.Amount); err != nil {
			return &Answer{Kind: in.Kind, Icon: "circle-alert", Title: "Check the amount", Detail: err.Error()}, nil
		}
		sg, err := f.Suggest(in.Kind, in.Title, in.Env, in.Currency)
		if err != nil {
			return nil, err
		}
		if sg.AccountID == 0 {
			what := "an account"
			if in.Currency != "" {
				what = "a " + in.Currency + " account"
			}
			return &Answer{Kind: in.Kind, Icon: "landmark", Title: "Add " + what + " first", Detail: "Entries need an account to go into.", Page: "finance/accounts"}, nil
		}
		amt, _ := finance.ParseAmount(in.Amount)
		body := finance.TxInput{Env: sg.Env, Kind: in.Kind, Title: in.Title, Date: in.Date, AccountID: sg.AccountID, Amount: finance.Amount(amt), Currency: sg.Currency,
			CategoryID: sg.CategoryID, PaymentMethod: sg.PaymentMethod, ClientRef: "ask-" + strconv.FormatInt(time.Now().UnixNano(), 36)}
		cat := sg.CategoryName
		if cat == "" {
			cat = "Uncategorised"
		}
		label, icon := "Add expense", "arrow-up-right"
		if in.Kind == "income" {
			label, icon = "Add income", "arrow-down-left"
		}
		return &Answer{Kind: in.Kind, Icon: icon, Title: in.Title + " — " + finance.FormatMoney(amt, sg.Currency),
			Rows: []askRow{{"Date", niceDate(in.Date)}, {"Account", sg.AccountName + " (" + sg.Env + ")"}, {"Category", cat}},
			Do:   &askDo{Label: label, Method: "POST", URL: "/api/finance/transactions", Body: body, Done: "Added to " + sg.AccountName, Page: "finance/transactions"}}, nil

	case "task":
		a := &Answer{Kind: "task", Icon: "list-checks", Title: in.Title, Do: &askDo{Label: "Add task", Method: "POST", URL: "/api/work/tasks",
			Body: map[string]any{"title": in.Title, "dueDate": in.Date, "priority": store.BoolInt(in.High)}, Done: "Task added", Page: "work"}}
		if in.Date != "" {
			a.Rows = []askRow{{"Due", niceDate(in.Date)}}
			a.Detail = "You get a reminder that morning"
		}
		return a, nil

	case "start":
		p := wk.FindProject(in.Title)
		if p == nil {
			return &Answer{Kind: "start", Icon: "play", Title: "Choose a project", Detail: "No active project matches “" + in.Title + "”.", Page: "work"}, nil
		}
		return &Answer{Kind: "start", Icon: "play", Title: "Track time on " + p.Name, Do: &askDo{Label: "Start timer", Method: "POST", URL: "/api/work/timer/start",
			Body: map[string]any{"projectId": p.ID}, Done: "Timer started", Page: "work"}}, nil

	case "stop":
		e := wk.Running()
		if e == nil {
			return &Answer{Kind: "stop", Icon: "clock", Title: "No timer is running", Page: "work"}, nil
		}
		return &Answer{Kind: "stop", Icon: "square", Title: e.ProjectName + " — " + duration(e.Seconds), Do: &askDo{Label: "Stop timer", Method: "POST", URL: "/api/work/timer/stop", Body: map[string]any{}, Done: "Timer stopped", Page: "work"}}, nil

	case "drives":
		a := &Answer{Kind: "drives", Icon: "hard-drive", Page: "storage"}
		var free uint64
		for _, d := range s.A.Storage.Drives(s.A.Settings.Get().StorageSnapshotHrs) {
			name := strings.TrimRight(d.Root, `\`)
			if !d.Ready || in.Drive != "" && !strings.EqualFold(name, in.Drive) || in.Drive == "" && d.Type != "fixed" {
				continue
			}
			free += d.Free
			a.Rows = append(a.Rows, askRow{strings.TrimSpace(name + " " + d.Label), bytesText(d.Free) + " free of " + bytesText(d.Total) + forecastText(d.Forecast)})
		}
		if len(a.Rows) == 0 {
			a.Title = "Drive " + in.Drive + " isn't connected"
			return a, nil
		}
		a.Title = bytesText(free) + " free"
		return a, nil

	case "health":
		rep := s.insights()
		a := &Answer{Kind: "health", Icon: "gauge", Title: fmt.Sprintf("%d / 100 — %s", rep.Score, rep.Grade), Detail: "Nothing needs doing right now", Page: "dashboard"}
		for i, x := range rep.Actions {
			if i < 5 {
				a.Rows = append(a.Rows, askRow{x.Title, x.Detail})
				a.Detail = "Worth doing, most urgent first"
			}
		}
		return a, nil

	case "top":
		snap, err := mon.Read()
		if err != nil {
			return nil, err
		}
		a := &Answer{Kind: "top", Icon: "activity", Title: fmt.Sprintf("Memory is %.0f%% used", float64(snap.System.MemLoad)), Detail: "Using the most memory now", Page: "monitor"}
		for i, p := range snap.Programs {
			if i < 6 {
				a.Rows = append(a.Rows, askRow{p.Name, bytesText(p.Memory)})
			}
		}
		return a, nil
	}
	return &Answer{}, nil
}

func forecastText(f storage.Forecast) string {
	if f.DaysLeft >= 0 && f.DaysLeft < 730 {
		return ", full around " + niceDate(f.FullOn)
	}
	return ""
}
