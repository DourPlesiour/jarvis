// Package assistant understands short everyday sentences typed into the
// command bar: "spent 500 on lunch", "income last month", "100 usd to bdt",
// "remind me to send the invoice friday". It is a small hand-written parser.
// Nothing is sent anywhere and nothing is learned from what you type.
package assistant

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Period is a date range with a readable name.
type Period struct{ From, To, Label string }

// Intent is what a sentence means.
type Intent struct {
	Kind     string // convert | calc | sum | balance | owed | owe | forecast | unbilled | hours | expense | income | task | start | stop | drives | health | top | ""
	Amount   string
	Currency string // "" when not said
	To       string
	Metric   string // income | expense | net
	Term     string
	Env      string // "" | personal | business
	Period   Period
	Date     string // YYYY-MM-DD
	Title    string
	High     bool
	Drive    string
	Value    float64
}

const df = "2006-01-02"

var (
	currencies = map[string]string{"usd": "USD", "$": "USD", "us$": "USD", "dollar": "USD", "dollars": "USD", "bdt": "BDT", "৳": "BDT", "tk": "BDT", "tk.": "BDT", "taka": "BDT",
		"aud": "AUD", "a$": "AUD", "au$": "AUD"}
	cur     = `(us\$|au\$|a\$|\$|৳|usd|bdt|aud|taka|tk\.?|dollars?)`
	num     = `([0-9][0-9,]*(?:\.[0-9]+)?|\.[0-9]+)`
	amountR = regexp.MustCompile(`(?i)(?:^|\s)(?:` + cur + `\s*` + num + `(k)?|` + num + `(k)?\s*` + cur + `?)(?:$|[\s,.!?])`)
	convR   = regexp.MustCompile(`(?i)^(?:convert\s+|what(?:'s| is)\s+|how much is\s+)?(?:` + cur + `\s*` + num + `(k)?|` + num + `(k)?\s*` + cur + `)\s+(?:to|in|into|as)\s+` + cur + `\s*\??$`)
	calcR   = regexp.MustCompile(`^[0-9.,+\-*/()%x×÷\s]+$`)
	opR     = regexp.MustCompile(`[+\-*/%x×÷]`)
	agoR    = regexp.MustCompile(`(?i)\b(\d{1,3}) days? ago\b`)
	inR     = regexp.MustCompile(`(?i)\bin (\d{1,3}) (day|week|month)s?\b`)
	lastNR  = regexp.MustCompile(`(?i)\b(?:last|past) (\d{1,3}) (day|week|month)s?\b`)
	yearR   = regexp.MustCompile(`\b(20\d\d)\b`)
	isoR    = regexp.MustCompile(`\b(20\d\d-\d\d-\d\d)\b`)
	dmR     = regexp.MustCompile(`(?i)\b(?:on |by )?(\d{1,2})(?:st|nd|rd|th)? (jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\b`)
	mdR     = regexp.MustCompile(`(?i)\b(?:on |by )?(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]* (\d{1,2})(?:st|nd|rd|th)?\b`)
	driveR  = regexp.MustCompile(`(?i)\b(?:drive |disk )?([a-z])(?::| drive\b| disk\b)`)
	expR    = regexp.MustCompile(`(?i)^(?:i |we )?(?:just )?(?:spent|paid|pay|bought|expense:?|add (?:an )?expense:?)\s+(.+)$`)
	incR    = regexp.MustCompile(`(?i)^(?:i |we )?(?:just )?(?:received|got paid|earned|income:|add (?:an )?income:?)\s+(.+)$`)
	taskR   = regexp.MustCompile(`(?i)^(?:please )?(?:remind me to|remind me|task:?|todo:?|to-do:?|add (?:a )?task:?|add (?:a )?todo:?|new task:?)\s+(.+)$`)
	startR  = regexp.MustCompile(`(?i)^(?:start (?:the |a )?timer(?: for| on)?|start tracking|track(?: time)?(?: for| on)?|start work(?:ing)?(?: on)?)\s*:?\s*(.*)$`)
	stopR   = regexp.MustCompile(`(?i)^(?:stop|end|pause)(?: the| my)? (?:timer|tracking|work|clock)\b`)
	spaces  = regexp.MustCompile(`\s+`)
	months  = []string{"january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"}
	days    = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
)

func has(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func word(s, w string) bool {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return !(r >= 'a' && r <= 'z') }) {
		if f == w {
			return true
		}
	}
	return false
}

func amountOf(m []string) (amount, currency string) {
	// groups: 1 cur 2 num 3 k | 4 num 5 k 6 cur
	n, k, c := m[2], m[3], m[1]
	if n == "" {
		n, k, c = m[4], m[5], m[6]
	}
	n = strings.ReplaceAll(n, ",", "")
	if k != "" {
		if f, err := strconv.ParseFloat(n, 64); err == nil {
			n = strconv.FormatFloat(f*1000, 'f', -1, 64)
		}
	}
	return n, currencies[strings.ToLower(c)]
}

// Parse works out what the text asks for. Kind is empty when it isn't sure,
// and the command bar then simply searches.
func Parse(text string, now time.Time) Intent {
	t := strings.TrimSpace(spaces.ReplaceAllString(text, " "))
	low := strings.ToLower(strings.TrimRight(t, "?!. "))
	if low == "" {
		return Intent{}
	}
	if m := convR.FindStringSubmatch(t); m != nil {
		a, c := amountOf(m)
		return Intent{Kind: "convert", Amount: a, Currency: c, To: currencies[strings.ToLower(m[7])]}
	}
	if calcR.MatchString(t) && opR.MatchString(t) {
		if v, ok := Calc(t); ok {
			return Intent{Kind: "calc", Value: v}
		}
	}
	if stopR.MatchString(t) {
		return Intent{Kind: "stop"}
	}
	if m := startR.FindStringSubmatch(t); m != nil {
		return Intent{Kind: "start", Title: strings.TrimSpace(m[1])}
	}
	if m := taskR.FindStringSubmatch(t); m != nil {
		date, rest := takeDate(m[1], now, true)
		in := Intent{Kind: "task", Date: date, Title: rest}
		if l := strings.ToLower(rest); has(l, "urgent", "important", "asap") || strings.HasSuffix(l, "!") {
			in.High = true
		}
		return in
	}
	question := has(low, "how much", "how many", "what", "did i", "did we", "total", "show") || strings.HasSuffix(t, "?")
	if !question {
		for _, k := range []struct {
			kind string
			re   *regexp.Regexp
		}{{"expense", expR}, {"income", incR}} {
			if m := k.re.FindStringSubmatch(t); m != nil {
				if in, ok := entry(k.kind, m[1], now); ok {
					return in
				}
			}
		}
	}

	in := Intent{Period: period(low, now)}
	switch {
	case word(low, "personal"):
		in.Env = "personal"
	case word(low, "business"):
		in.Env = "business"
	}
	switch {
	case has(low, "owe me", "owes me", "owed to me", "unpaid invoice", "overdue invoice", "outstanding invoice"):
		in.Kind = "owed"
	case has(low, "i owe", "we owe", "unpaid bill", "overdue bill", "bills due"):
		in.Kind = "owe"
	case has(low, "unbilled", "not billed"):
		in.Kind = "unbilled"
	case has(low, "run out of money", "run out of cash", "forecast", "cash flow", "runway"):
		in.Kind = "forecast"
	case has(low, "hours") && has(low, "work", "track", "how many", "logged") || has(low, "how long did i work"):
		in.Kind = "hours"
	case has(low, "drive", "disk", "free space", "space left", "storage space") || has(low, "space") && has(low, "left", "much", "free"):
		in.Kind = "drives"
		if m := driveR.FindStringSubmatch(low); m != nil {
			in.Drive = strings.ToUpper(m[1]) + ":"
		}
	case has(low, "health", "how is my pc", "how's my pc", "check my pc", "what should i do", "anything to do"):
		in.Kind = "health"
	case has(low, "slow", "using memory", "using ram", "using my ram", "using cpu", "using my cpu", "eating", "hogging"):
		in.Kind = "top"
	case has(low, "balance", "how much money", "how much cash", "money do i have", "cash do i have", "net worth"):
		in.Kind = "balance"
	default:
		in.Kind = "sum"
		switch {
		case has(low, "profit", "net income", "cash flow") || word(low, "net"):
			in.Metric = "net"
		case has(low, "spent", "spend", "expense", "spending", "cost"):
			in.Metric = "expense"
		case has(low, "income", "earn", "revenue", "received", "make", "made"):
			in.Metric = "income"
		default:
			return Intent{}
		}
		if !question && in.Period.From == "" && len(strings.Fields(low)) > 2 && !has(low, " on ", " from ") {
			return Intent{}
		}
		if in.Period.From == "" {
			in.Period = period("this month", now)
		}
		in.Term = term(low)
	}
	return in
}

var termR = regexp.MustCompile(`\b(?:on|for|from|at|with)\s+(.+)$`)

// term is what a money question is about: "… on software last month".
func term(low string) string {
	m := termR.FindStringSubmatch(low)
	if m == nil {
		return ""
	}
	s := " " + m[1] + " "
	for _, r := range []*regexp.Regexp{lastNR, isoR} {
		s = r.ReplaceAllString(s, " ")
	}
	for _, w := range []string{"this week", "last week", "this month", "last month", "this quarter", "last quarter", "this year", "last year", "today", "yesterday", "so far", "personal", "business", "all time", "ever", "in total", "in "} {
		s = strings.ReplaceAll(s, " "+w, " ")
	}
	for _, mo := range months {
		s = strings.ReplaceAll(s, " "+mo+" ", " ")
	}
	s = yearR.ReplaceAllString(s, " ")
	return strings.TrimSpace(spaces.ReplaceAllString(s, " "))
}

func entry(kind, rest string, now time.Time) (Intent, bool) {
	date, rest := takeDate(rest, now, false)
	if date == "" {
		date = now.Format(df)
	}
	in := Intent{Kind: kind, Date: date}
	padded := " " + rest + " "
	m := amountR.FindStringSubmatchIndex(padded)
	if m == nil {
		return in, false
	}
	sub := make([]string, 7)
	for i := range sub {
		if m[2*i] >= 0 {
			sub[i] = padded[m[2*i]:m[2*i+1]]
		}
	}
	in.Amount, in.Currency = amountOf(sub)
	title := strings.TrimSpace(padded[:m[0]] + " " + padded[m[1]:])
	for {
		l := strings.ToLower(title)
		cut := false
		for _, p := range []string{"on ", "for ", "from ", "at ", "to ", "by "} {
			if strings.HasPrefix(l, p) {
				title, cut = strings.TrimSpace(title[len(p):]), true
				break
			}
		}
		if !cut {
			break
		}
	}
	l := strings.ToLower(title)
	for _, e := range []string{"personal", "business"} {
		if strings.HasSuffix(l, " "+e) || strings.HasSuffix(l, "("+e+")") {
			in.Env = e
			title = strings.TrimSpace(strings.TrimRight(title[:len(title)-len(e)-1], "( "))
			break
		}
	}
	title = strings.Trim(title, " ,.;:-")
	for _, w := range []string{" for", " on", " from", " at", " to", " of"} {
		title = strings.TrimSpace(strings.TrimSuffix(title, w))
	}
	if title == "" {
		return in, false
	}
	r := []rune(title)
	in.Title = strings.ToUpper(string(r[0])) + string(r[1:])
	return in, true
}

func monthIndex(s string) time.Month {
	for i, m := range months {
		if strings.HasPrefix(m, strings.ToLower(s)) {
			return time.Month(i + 1)
		}
	}
	return 0
}

// takeDate finds a date in the text and returns it with the text left over.
// Dates without a year are the next one for tasks and the last one for money.
func takeDate(s string, now time.Time, future bool) (string, string) {
	low := strings.ToLower(s)
	done := func(d time.Time, from, to int) (string, string) {
		rest := strings.TrimSpace(s[:from]) + " " + strings.TrimSpace(s[to:])
		rest = strings.TrimSpace(rest)
		for _, w := range []string{" by", " on", " due", " before"} {
			rest = strings.TrimSuffix(rest, w)
		}
		return d.Format(df), strings.Trim(rest, " ,")
	}
	if len(low) != len(s) {
		return "", s // unusual letters changed length: don't cut blindly
	}
	if m := isoR.FindStringIndex(low); m != nil {
		if d, err := time.Parse(df, low[m[0]:m[1]]); err == nil {
			return done(d, m[0], m[1])
		}
	}
	if m := agoR.FindStringSubmatchIndex(low); m != nil && !future {
		n, _ := strconv.Atoi(low[m[2]:m[3]])
		return done(now.AddDate(0, 0, -n), m[0], m[1])
	}
	if m := inR.FindStringSubmatchIndex(low); m != nil && future {
		n, _ := strconv.Atoi(low[m[2]:m[3]])
		d := now.AddDate(0, 0, n)
		switch low[m[4]:m[5]] {
		case "week":
			d = now.AddDate(0, 0, 7*n)
		case "month":
			d = now.AddDate(0, n, 0)
		}
		return done(d, m[0], m[1])
	}
	type rel struct {
		w string
		d int
	}
	for _, r := range []rel{{"day after tomorrow", 2}, {"tomorrow", 1}, {"yesterday", -1}, {"today", 0}, {"tonight", 0}, {"next week", 7}} {
		if i := wordIndex(low, r.w); i >= 0 {
			return done(now.AddDate(0, 0, r.d), i, i+len(r.w))
		}
	}
	dm := func(day string, mon string) (time.Time, bool) {
		n, _ := strconv.Atoi(day)
		d := time.Date(now.Year(), monthIndex(mon), n, 0, 0, 0, 0, now.Location())
		if d.Day() != n {
			return d, false
		}
		today := now.Format(df)
		if future && d.Format(df) < today {
			d = d.AddDate(1, 0, 0)
		} else if !future && d.Format(df) > today {
			d = d.AddDate(-1, 0, 0)
		}
		return d, true
	}
	if m := dmR.FindStringSubmatchIndex(low); m != nil {
		if d, ok := dm(low[m[2]:m[3]], low[m[4]:m[5]]); ok {
			return done(d, m[0], m[1])
		}
	}
	if m := mdR.FindStringSubmatchIndex(low); m != nil {
		if d, ok := dm(low[m[4]:m[5]], low[m[2]:m[3]]); ok {
			return done(d, m[0], m[1])
		}
	}
	for i, n := range days {
		if at := wordIndex(low, n); at >= 0 {
			diff := (i - int(now.Weekday()) + 7) % 7
			from := at
			if strings.HasSuffix(low[:at], "next ") {
				from = at - 5
			} else if strings.HasSuffix(low[:at], "last ") {
				from = at - 5
			}
			if future {
				if diff == 0 {
					diff = 7
				}
			} else if diff = diff - 7; diff == -7 && from == at {
				diff = 0
			}
			return done(now.AddDate(0, 0, diff), from, at+len(n))
		}
	}
	return "", s
}

func wordIndex(s, w string) int {
	from := 0
	for {
		i := strings.Index(s[from:], w)
		if i < 0 {
			return -1
		}
		i += from
		before, after := i == 0 || s[i-1] == ' ', i+len(w) == len(s) || strings.ContainsRune(" ,.!?", rune(s[i+len(w)]))
		if before && after {
			return i
		}
		from = i + 1
	}
}

// period finds a period in a question; From is empty when none is named.
func period(low string, now time.Time) Period {
	d := func(t time.Time) string { return t.Format(df) }
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	jan := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
	mon := now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
	q := time.Date(now.Year(), time.Month((int(now.Month())-1)/3*3+1), 1, 0, 0, 0, 0, now.Location())
	if m := lastNR.FindStringSubmatch(low); m != nil {
		n, _ := strconv.Atoi(m[1])
		from := now.AddDate(0, 0, -n+1)
		switch m[2] {
		case "week":
			from = now.AddDate(0, 0, -7*n+1)
		case "month":
			from = now.AddDate(0, -n, 1)
		}
		return Period{d(from), d(now), "in the last " + m[1] + " " + m[2] + "s"}
	}
	switch {
	case has(low, "last month"):
		return Period{d(first.AddDate(0, -1, 0)), d(first.AddDate(0, 0, -1)), "last month"}
	case has(low, "this month"):
		return Period{d(first), d(now), "this month"}
	case has(low, "last week"):
		return Period{d(mon.AddDate(0, 0, -7)), d(mon.AddDate(0, 0, -1)), "last week"}
	case has(low, "this week"):
		return Period{d(mon), d(now), "this week"}
	case has(low, "last quarter"):
		return Period{d(q.AddDate(0, -3, 0)), d(q.AddDate(0, 0, -1)), "last quarter"}
	case has(low, "this quarter"):
		return Period{d(q), d(now), "this quarter"}
	case has(low, "last year"):
		return Period{d(jan.AddDate(-1, 0, 0)), d(jan.AddDate(0, 0, -1)), "last year"}
	case has(low, "this year"):
		return Period{d(jan), d(now), "this year"}
	case has(low, "yesterday"):
		y := d(now.AddDate(0, 0, -1))
		return Period{y, y, "yesterday"}
	case word(low, "today"):
		return Period{d(now), d(now), "today"}
	case has(low, "all time", " ever", "in total"):
		return Period{"2000-01-01", d(now), "in total"}
	}
	year := 0
	if m := yearR.FindString(low); m != "" {
		year, _ = strconv.Atoi(m)
	}
	for i, m := range months {
		if m == "may" && !has(low, "in may", "may 20") {
			continue
		}
		if word(low, m) || len(m) > 4 && word(low, m[:3]) {
			y := year
			if y == 0 {
				y = now.Year()
				if time.Month(i+1) > now.Month() {
					y--
				}
			}
			s := time.Date(y, time.Month(i+1), 1, 0, 0, 0, 0, now.Location())
			return Period{d(s), d(s.AddDate(0, 1, -1)), "in " + s.Format("January 2006")}
		}
	}
	if year > 0 {
		return Period{strconv.Itoa(year) + "-01-01", strconv.Itoa(year) + "-12-31", "in " + strconv.Itoa(year)}
	}
	return Period{}
}

// Calc evaluates + - * / % and brackets.
func Calc(s string) (float64, bool) {
	s = strings.NewReplacer(",", "", " ", "", "x", "*", "×", "*", "÷", "/").Replace(s)
	p := &calc{s: s}
	v := p.sum(0)
	if p.bad || p.i != len(s) || v != v || v > 1e15 || v < -1e15 {
		return 0, false
	}
	return v, true
}

type calc struct {
	s   string
	i   int
	bad bool
}

func (p *calc) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *calc) sum(depth int) float64 {
	v := p.product(depth)
	for p.peek() == '+' || p.peek() == '-' {
		op := p.s[p.i]
		p.i++
		r := p.product(depth)
		if op == '+' {
			v += r
		} else {
			v -= r
		}
	}
	return v
}

func (p *calc) product(depth int) float64 {
	v := p.unit(depth)
	for p.peek() == '*' || p.peek() == '/' {
		op := p.s[p.i]
		p.i++
		r := p.unit(depth)
		if op == '*' {
			v *= r
		} else if r == 0 {
			p.bad = true
		} else {
			v /= r
		}
	}
	return v
}

func (p *calc) unit(depth int) float64 {
	if depth > 50 {
		p.bad = true
		return 0
	}
	if p.peek() == '-' {
		p.i++
		return -p.unit(depth + 1)
	}
	var v float64
	if p.peek() == '(' {
		p.i++
		v = p.sum(depth + 1)
		if p.peek() != ')' {
			p.bad = true
			return 0
		}
		p.i++
	} else {
		st := p.i
		for c := p.peek(); c >= '0' && c <= '9' || c == '.'; c = p.peek() {
			p.i++
		}
		f, err := strconv.ParseFloat(p.s[st:p.i], 64)
		if err != nil {
			p.bad = true
			return 0
		}
		v = f
	}
	for p.peek() == '%' {
		p.i++
		v /= 100
	}
	return v
}
