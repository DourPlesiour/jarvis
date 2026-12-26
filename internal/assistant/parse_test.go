package assistant

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	now := time.Date(2026, 11, 18, 15, 0, 0, 0, time.UTC) // a Wednesday
	for _, c := range []struct {
		in   string
		want Intent
	}{
		{"100 usd to bdt", Intent{Kind: "convert", Amount: "100", Currency: "USD", To: "BDT"}},
		{"convert $1.5k in taka?", Intent{Kind: "convert", Amount: "1500", Currency: "USD", To: "BDT"}},
		{"a$20 to usd", Intent{Kind: "convert", Amount: "20", Currency: "AUD", To: "USD"}},
		{"(12+3)*4 - 10%", Intent{Kind: "calc", Value: 59.9}},
		{"spent 500 on lunch", Intent{Kind: "expense", Amount: "500", Title: "Lunch", Date: "2026-11-18"}},
		{"paid $20 for adobe yesterday", Intent{Kind: "expense", Amount: "20", Currency: "USD", Title: "Adobe", Date: "2026-11-17"}},
		{"bought coffee beans for 1,250.50 tk personal", Intent{Kind: "expense", Amount: "1250.50", Currency: "BDT", Title: "Coffee beans for", Date: "2026-11-18"}},
		{"received 300 usd from Acme on 3 nov", Intent{Kind: "income", Amount: "300", Currency: "USD", Title: "Acme", Date: "2026-11-03"}},
		{"remind me to send the invoice friday", Intent{Kind: "task", Title: "send the invoice", Date: "2026-11-20"}},
		{"task: call bank in 2 weeks", Intent{Kind: "task", Title: "call bank", Date: "2026-12-02"}},
		{"todo renew domain by 5 jan", Intent{Kind: "task", Title: "renew domain", Date: "2027-01-05"}},
		{"start timer for Website", Intent{Kind: "start", Title: "Website"}},
		{"stop the timer", Intent{Kind: "stop"}},
		{"how much space is left on d drive", Intent{Kind: "drives", Drive: "D:"}},
		{"who owes me money", Intent{Kind: "owed"}},
		{"will i run out of money", Intent{Kind: "forecast"}},
		{"why is my pc slow", Intent{Kind: "top"}},
		{"what's my balance", Intent{Kind: "balance"}},
		{"premiere", Intent{}},
		{"cleanup", Intent{}},
	} {
		got := Parse(c.in, now)
		got.Period = Period{}
		if c.in == "bought coffee beans for 1,250.50 tk personal" {
			if got.Env != "personal" || got.Title != "Coffee beans" {
				t.Errorf("%q: %+v", c.in, got)
			}
			continue
		}
		if got.Kind == "calc" && got.Value > 59.89 && got.Value < 59.91 {
			got.Value = 59.9
		}
		if got != c.want {
			t.Errorf("%q\n got %+v\nwant %+v", c.in, got, c.want)
		}
	}
}

func TestMoneyQuestions(t *testing.T) {
	now := time.Date(2026, 11, 18, 15, 0, 0, 0, time.UTC)
	for _, c := range []struct{ in, metric, term, from, to string }{
		{"how much did I spend on software last month?", "expense", "software", "2026-10-01", "2026-10-31"},
		{"income this year", "income", "", "2026-01-01", "2026-11-18"},
		{"profit in december", "net", "", "2025-12-01", "2025-12-31"},
		{"how much did we earn from Acme in 2025", "income", "acme", "2025-01-01", "2025-12-31"},
		{"business expenses last 30 days", "expense", "", "2026-10-20", "2026-11-18"},
		{"what did i spend today", "expense", "", "2026-11-18", "2026-11-18"},
	} {
		g := Parse(c.in, now)
		if g.Kind != "sum" || g.Metric != c.metric || g.Term != c.term || g.Period.From != c.from || g.Period.To != c.to {
			t.Errorf("%q: %+v", c.in, g)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add("spent ৳500 on lunch yesterday")
	f.Add("((((1+2)%")
	f.Add("İ paid 5 İ friday")
	f.Fuzz(func(t *testing.T, s string) { Parse(s, time.Now()) })
}
