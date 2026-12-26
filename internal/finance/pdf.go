package finance

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
)

// Embedded fonts (SIL Open Font License, see fonts/OFL.txt). Noto Sans covers
// Latin text; Noto Sans Bengali supplies the Taka sign (৳) and Bengali letters.
var (
	//go:embed fonts/NotoSans-400Regular.ttf
	fontRegular []byte
	//go:embed fonts/NotoSans-700Bold.ttf
	fontBold []byte
	//go:embed fonts/NotoSansBengali-400Regular.ttf
	fontBnRegular []byte
	//go:embed fonts/NotoSansBengali-700Bold.ttf
	fontBnBold []byte
)

func newPDF(orientation string) *fpdf.Fpdf {
	pdf := fpdf.New(orientation, "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("noto", "", fontRegular)
	pdf.AddUTF8FontFromBytes("noto", "B", fontBold)
	pdf.AddUTF8FontFromBytes("notobn", "", fontBnRegular)
	pdf.AddUTF8FontFromBytes("notobn", "B", fontBnBold)
	pdf.SetCreator("Jarvis", true)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AliasNbPages("{nb}")
	return pdf
}

func hasBengali(s string) bool {
	for _, r := range s {
		if r >= 0x0980 && r <= 0x09FF {
			return true
		}
	}
	return false
}

// setFont picks the font family that can draw s.
func setFont(pdf *fpdf.Fpdf, style string, size float64, s string) {
	fam := "noto"
	if hasBengali(s) {
		fam = "notobn"
	}
	pdf.SetFont(fam, style, size)
}

// cell draws one line of text with the right font.
func cell(pdf *fpdf.Fpdf, w, h float64, s, style string, size float64, align string, fill bool, border string) {
	setFont(pdf, style, size, s)
	pdf.CellFormat(w, h, s, border, 0, align, fill, 0, "")
}

// fit shortens s with an ellipsis so it fits in w.
func fit(pdf *fpdf.Fpdf, s string, w float64, style string, size float64) string {
	setFont(pdf, style, size, s)
	if pdf.GetStringWidth(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 1 {
		r = r[:len(r)-1]
		if pdf.GetStringWidth(string(r)+"…") <= w {
			return string(r) + "…"
		}
	}
	return ""
}

// lines wraps text into lines that fit in w.
func lines(pdf *fpdf.Fpdf, s string, w float64, style string, size float64) []string {
	setFont(pdf, style, size, s)
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if strings.TrimSpace(para) == "" {
			out = append(out, "")
			continue
		}
		out = append(out, pdf.SplitText(para, w)...)
	}
	return out
}

func hexColor(h string) (int, int, int) {
	h = strings.TrimPrefix(strings.TrimSpace(h), "#")
	if len(h) != 6 {
		return 42, 128, 227
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 42, 128, 227
	}
	return int(v >> 16 & 255), int(v >> 8 & 255), int(v & 255)
}

func niceDate(d string) string {
	t, err := time.Parse(DateFmt, d)
	if err != nil {
		return d
	}
	return t.Format("2 Jan 2006")
}

func registerLogo(pdf *fpdf.Fpdf, dataURL string) (name string, w, h float64, ok bool) {
	typ := ""
	switch {
	case strings.HasPrefix(dataURL, "data:image/png;base64,"):
		typ = "PNG"
	case strings.HasPrefix(dataURL, "data:image/jpeg;base64,"):
		typ = "JPG"
	default:
		return "", 0, 0, false
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[strings.Index(dataURL, ",")+1:])
	if err != nil {
		return "", 0, 0, false
	}
	info := pdf.RegisterImageOptionsReader("logo", fpdf.ImageOptions{ImageType: typ}, bytes.NewReader(raw))
	if pdf.Err() || info == nil {
		pdf.ClearError()
		return "", 0, 0, false
	}
	iw, ih := info.Width(), info.Height()
	if iw <= 0 || ih <= 0 {
		return "", 0, 0, false
	}
	// fit within 55 × 20 mm
	w, h = 55, 55*ih/iw
	if h > 20 {
		h, w = 20, 20*iw/ih
	}
	return "logo", w, h, true
}

// InvoicePDF renders an invoice. It works offline; fonts are embedded.
func (s *Service) InvoicePDF(w io.Writer, v *Invoice) error {
	st := s.Settings()
	pdf := newPDF("P")
	ar, ag, ab := hexColor(st.InvoiceAccentColor)
	const L, R, pageH, bottom = 16.0, 194.0, 297.0, 20.0
	width := R - L
	gray := func() { pdf.SetTextColor(100, 108, 122) }
	black := func() { pdf.SetTextColor(23, 27, 35) }
	pdf.SetFooterFunc(func() {
		pdf.SetY(pageH - 13)
		pdf.SetDrawColor(220, 224, 232)
		pdf.Line(L, pageH-14, R, pageH-14)
		gray()
		left := v.Number
		if v.BusinessName != "" {
			left += " · " + v.BusinessName
		}
		pdf.SetX(L)
		cell(pdf, width/2, 5, left, "", 7.5, "L", false, "")
		cell(pdf, width/2, 5, fmt.Sprintf("Page %d of {nb}", pdf.PageNo()), "", 7.5, "R", false, "")
	})
	pdf.AddPage()

	// ---- left: logo + business
	y := 14.0
	if name, lw, lh, ok := registerLogo(pdf, st.Logo); ok {
		pdf.ImageOptions(name, L, y, lw, lh, false, fpdf.ImageOptions{}, 0, "")
		y += lh + 3
	}
	black()
	if v.BusinessName != "" {
		pdf.SetXY(L, y)
		cell(pdf, 95, 6, fit(pdf, v.BusinessName, 95, "B", 12.5), "B", 12.5, "L", false, "")
		y += 6.5
	}
	gray()
	for _, ln := range lines(pdf, v.BusinessDetails, 95, "", 8.5) {
		pdf.SetXY(L, y)
		cell(pdf, 95, 4.1, ln, "", 8.5, "L", false, "")
		y += 4.1
	}
	leftBottom := y

	// ---- right: title + meta
	pdf.SetTextColor(ar, ag, ab)
	pdf.SetXY(118, 13)
	cell(pdf, R-118, 10, "INVOICE", "B", 22, "R", false, "")
	ry := 25.0
	meta := [][2]string{{"Invoice no.", v.Number}, {"Issue date", niceDate(v.IssueDate)}, {"Due date", niceDate(v.DueDate)}}
	if v.Revision > 0 {
		meta = append(meta, [2]string{"Revision", strconv.Itoa(v.Revision)})
	}
	due := v.ClientBalance
	if v.StoredStatus == "draft" {
		due = v.Totals.Total
	}
	meta = append(meta, [2]string{"Amount due", FormatMoney(int64(due), v.Currency)})
	for i, m := range meta {
		pdf.SetXY(118, ry)
		gray()
		cell(pdf, 32, 5.2, m[0], "", 8.5, "L", false, "")
		black()
		style := ""
		size := 9.0
		if i == len(meta)-1 {
			style, size = "B", 10.5
		}
		cell(pdf, R-150, 5.2, m[1], style, size, "R", false, "")
		ry += 5.6
	}
	y = maxf(leftBottom, ry) + 7

	// ---- bill to
	pdf.SetXY(L, y)
	pdf.SetTextColor(ar, ag, ab)
	cell(pdf, 80, 5, "BILL TO", "B", 8, "L", false, "")
	y += 5.5
	black()
	pdf.SetXY(L, y)
	cell(pdf, 120, 5.5, fit(pdf, v.CustomerName, 120, "B", 10.5), "B", 10.5, "L", false, "")
	y += 5.8
	gray()
	for _, part := range []string{v.CustomerCompany, v.CustomerAddress, v.CustomerEmail, v.CustomerPhone} {
		for _, ln := range lines(pdf, part, 120, "", 8.8) {
			if strings.TrimSpace(part) == "" {
				continue
			}
			pdf.SetXY(L, y)
			cell(pdf, 120, 4.3, ln, "", 8.8, "L", false, "")
			y += 4.3
		}
	}
	y += 6

	// ---- lines table
	hasDisc := false
	for _, l := range v.Lines {
		if l.DiscountBP > 0 {
			hasDisc = true
		}
	}
	type col struct {
		title string
		w     float64
		align string
	}
	cols := []col{{"Description", 94, "L"}, {"Qty", 16, "R"}, {"Unit price", 34, "R"}, {"Amount", 34, "R"}}
	if hasDisc {
		cols = []col{{"Description", 80, "L"}, {"Qty", 14, "R"}, {"Unit price", 30, "R"}, {"Disc.", 18, "R"}, {"Amount", 36, "R"}}
	}
	header := func() {
		pdf.SetFillColor(ar, ag, ab)
		pdf.SetTextColor(255, 255, 255)
		pdf.SetXY(L, y)
		for _, c := range cols {
			cell(pdf, c.w, 7.5, " "+c.title+" ", "B", 8.5, c.align, true, "")
		}
		y += 7.5
		black()
	}
	header()
	pdf.SetDrawColor(226, 230, 237)
	for i, l := range v.Lines {
		desc := lines(pdf, l.Description, cols[0].w-3, "", 9)
		rowH := float64(len(desc))*4.6 + 3.2
		if y+rowH > pageH-bottom-8 {
			pdf.AddPage()
			y = 16
			header()
		}
		if i%2 == 1 {
			pdf.SetFillColor(247, 249, 252)
			pdf.Rect(L, y, width, rowH, "F")
		}
		black()
		for j, ln := range desc {
			pdf.SetXY(L+1.5, y+1.6+float64(j)*4.6)
			cell(pdf, cols[0].w-3, 4.6, ln, "", 9, "L", false, "")
		}
		vals := []string{FormatQty(l.QtyMilli), FormatMoney(int64(l.UnitPrice), v.Currency), FormatMoney(int64(l.Total), v.Currency)}
		if hasDisc {
			d := ""
			if l.DiscountBP > 0 {
				d = FormatBP(l.DiscountBP) + "%"
			}
			vals = []string{FormatQty(l.QtyMilli), FormatMoney(int64(l.UnitPrice), v.Currency), d, FormatMoney(int64(l.Total), v.Currency)}
		}
		x := L + cols[0].w
		for k, val := range vals {
			pdf.SetXY(x, y+1.6)
			cell(pdf, cols[k+1].w-1.5, 4.6, val, "", 9, "R", false, "")
			x += cols[k+1].w
		}
		y += rowH
		pdf.Line(L, y, R, y)
	}
	y += 4

	// ---- totals
	type tl struct {
		label, value string
		bold         bool
	}
	tot := []tl{{"Subtotal", FormatMoney(int64(v.Totals.Subtotal), v.Currency), false}}
	if v.Totals.LineDiscount > 0 {
		tot = append(tot, tl{"Line discounts", "-" + FormatMoney(int64(v.Totals.LineDiscount), v.Currency), false})
	}
	if v.Totals.Discount > 0 {
		lbl := "Discount"
		if v.DiscountType == "percent" {
			lbl += " (" + v.DiscountValue + "%)"
		}
		tot = append(tot, tl{lbl, "-" + FormatMoney(int64(v.Totals.Discount), v.Currency), false})
	}
	if v.Totals.Tax > 0 {
		tot = append(tot, tl{v.TaxDescription, FormatMoney(int64(v.Totals.Tax), v.Currency), false})
	}
	tot = append(tot, tl{"Total (" + v.Currency + ")", FormatMoney(int64(v.Totals.Total), v.Currency), true})
	if v.Paid > 0 {
		tot = append(tot, tl{"Paid", "-" + FormatMoney(int64(v.ClientPaid), v.Currency), false})
		tot = append(tot, tl{"Balance due", FormatMoney(int64(v.ClientBalance), v.Currency), true})
	}
	if y+float64(len(tot))*6.5+4 > pageH-bottom-8 {
		pdf.AddPage()
		y = 16
	}
	tx := 104.0
	for _, t := range tot {
		if t.bold {
			pdf.SetFillColor(240, 244, 250)
			pdf.Rect(tx, y-0.6, R-tx, 7.2, "F")
		}
		pdf.SetXY(tx+2, y)
		style, size := "", 9.2
		if t.bold {
			style, size = "B", 10.5
		}
		gray()
		if t.bold {
			black()
		}
		cell(pdf, 48, 6, t.label, style, size, "L", false, "")
		black()
		cell(pdf, R-tx-52, 6, t.value, style, size, "R", false, "")
		y += t2(t.bold)
	}
	y += 6

	// ---- payment instructions, notes, terms
	block := func(title, body string) {
		body = strings.TrimSpace(body)
		if body == "" {
			return
		}
		ls := lines(pdf, body, width, "", 8.8)
		need := 6 + float64(len(ls))*4.3
		if y+min(need, 30) > pageH-bottom-6 {
			pdf.AddPage()
			y = 16
		}
		pdf.SetXY(L, y)
		pdf.SetTextColor(ar, ag, ab)
		cell(pdf, width, 5, strings.ToUpper(title), "B", 8, "L", false, "")
		y += 5.5
		gray()
		for _, ln := range ls {
			if y > pageH-bottom-4 {
				pdf.AddPage()
				y = 16
				gray()
			}
			pdf.SetXY(L, y)
			cell(pdf, width, 4.3, ln, "", 8.8, "L", false, "")
			y += 4.3
		}
		y += 4
	}
	block("Payment instructions", v.PaymentInstructions)
	block("Notes", v.Notes)
	block("Terms", v.Terms)
	if len(v.Payments) > 0 {
		var b strings.Builder
		// list payments as the client made them, fee included
		left := int64(v.ClientPaid)
		for i, p := range v.Payments {
			amt := int64(p.Amount)
			if v.Totals.Receivable > 0 && v.Totals.Receivable != v.Totals.Total {
				amt = MulRound(amt, newRat(int64(v.Totals.Total), int64(v.Totals.Receivable)))
				if i == len(v.Payments)-1 {
					amt = left // rounding goes to the last one so the list adds up
				}
				left -= amt
			}
			fmt.Fprintf(&b, "%s — %s received%s\n", niceDate(p.Date), FormatMoney(amt, p.Currency), strings.TrimSuffix(" ("+p.PaymentMethod+")", " ()"))
		}
		block("Payments received", b.String())
	}

	// ---- status stamp
	stamp, sr, sg, sb := "", 0, 0, 0
	switch v.Status {
	case "paid":
		stamp, sr, sg, sb = "PAID", 31, 143, 92
	case "draft":
		stamp, sr, sg, sb = "DRAFT", 140, 148, 160
	case "cancelled":
		stamp, sr, sg, sb = "CANCELLED", 210, 60, 64
	}
	if stamp != "" {
		pdf.SetPage(1)
		pdf.SetAlpha(0.18, "Normal")
		pdf.SetTextColor(sr, sg, sb)
		pdf.SetFont("noto", "B", 64)
		pdf.TransformBegin()
		pdf.TransformRotate(28, 105, 160)
		tw := pdf.GetStringWidth(stamp)
		pdf.Text(105-tw/2, 168, stamp)
		pdf.TransformEnd()
		pdf.SetAlpha(1, "Normal")
	}
	pdf.SetTitle(v.Number+" — "+v.CustomerName, true)
	pdf.SetAuthor(v.BusinessName, true)
	if pdf.Err() {
		return pdf.Error()
	}
	return pdf.Output(w)
}

func t2(bold bool) float64 {
	if bold {
		return 7.4
	}
	return 6.2
}

// ReportPDF renders a report table (landscape for wide reports).
func (s *Service) ReportPDF(w io.Writer, r *Report) error {
	orient := "P"
	pw, ph := 210.0, 297.0
	if len(r.Columns) > 6 {
		orient, pw, ph = "L", 297.0, 210.0
	}
	pdf := newPDF(orient)
	const L, bottom = 12.0, 14.0
	R := pw - 12
	width := R - L
	pdf.SetFooterFunc(func() {
		pdf.SetY(ph - 9)
		pdf.SetTextColor(120, 128, 140)
		pdf.SetX(L)
		cell(pdf, width/2, 4, "Jarvis · "+r.Title+" · generated "+r.Generated, "", 7, "L", false, "")
		cell(pdf, width/2, 4, fmt.Sprintf("Page %d of {nb}", pdf.PageNo()), "", 7, "R", false, "")
	})
	pdf.AddPage()
	y := 12.0
	pdf.SetTextColor(23, 27, 35)
	pdf.SetXY(L, y)
	cell(pdf, width, 8, r.Title, "B", 15, "L", false, "")
	y += 8
	pdf.SetTextColor(90, 100, 117)
	pdf.SetXY(L, y)
	cell(pdf, width, 5, r.Subtitle, "", 9, "L", false, "")
	y += 6.5
	for _, wv := range r.Warnings {
		pdf.SetTextColor(184, 116, 15)
		for _, ln := range lines(pdf, "Warning: "+wv, width, "", 8) {
			pdf.SetXY(L, y)
			cell(pdf, width, 4, ln, "", 8, "L", false, "")
			y += 4
		}
	}
	y += 2
	// column widths by type
	weights := make([]float64, len(r.Columns))
	var total float64
	for i, c := range r.Columns {
		wgt := 1.0
		switch c.Type {
		case "text":
			wgt = 1.8
			if i == 0 {
				wgt = 2.6
			}
			if c.Key == "currency" {
				wgt = 0.6
			}
		case "money":
			wgt = 1.35
		case "int", "pct":
			wgt = 0.75
		case "date":
			wgt = 1.0
		}
		weights[i] = wgt
		total += wgt
	}
	cw := make([]float64, len(weights))
	for i := range weights {
		cw[i] = width * weights[i] / total
	}
	size := 8.0
	if len(r.Columns) > 9 {
		size = 7.2
	}
	header := func() {
		pdf.SetFillColor(232, 238, 247)
		pdf.SetTextColor(60, 68, 82)
		pdf.SetXY(L, y)
		for i, c := range r.Columns {
			al := "L"
			if c.Type == "money" || c.Type == "int" || c.Type == "pct" {
				al = "R"
			}
			cell(pdf, cw[i], 6.5, " "+fit(pdf, c.Label, cw[i]-2, "B", size)+" ", "B", size, al, true, "")
		}
		y += 6.5
	}
	header()
	pdf.SetDrawColor(225, 229, 236)
	for _, row := range r.Rows {
		style, _ := row["_style"].(string)
		h := 5.4
		if y+h > ph-bottom {
			pdf.AddPage()
			y = 12
			header()
		}
		fs := ""
		switch style {
		case "head":
			pdf.SetFillColor(246, 248, 251)
			pdf.Rect(L, y, width, h, "F")
			fs = "B"
		case "sub":
			fs = "B"
			pdf.Line(L, y, R, y)
		case "total":
			pdf.SetFillColor(236, 241, 249)
			pdf.Rect(L, y, width, h, "F")
			pdf.Line(L, y, R, y)
			fs = "B"
		}
		pdf.SetTextColor(23, 27, 35)
		if style == "note" {
			pdf.SetTextColor(100, 108, 122)
		}
		x := L
		for i, c := range r.Columns {
			txt := cellText(c, row, r.Currency, true)
			al := "L"
			if c.Type == "money" || c.Type == "int" || c.Type == "pct" {
				al = "R"
			}
			if style == "head" && i == 0 {
				// group headings may span the row
				pdf.SetXY(x, y)
				cell(pdf, width, h, " "+fit(pdf, txt, width-2, fs, size), fs, size, "L", false, "")
				break
			}
			pdf.SetXY(x, y)
			cell(pdf, cw[i], h, " "+fit(pdf, txt, cw[i]-2.2, fs, size)+" ", fs, size, al, false, "")
			x += cw[i]
		}
		y += h
	}
	y += 4
	pdf.SetTextColor(90, 100, 117)
	for _, n := range append([]string{r.Basis}, r.Notes...) {
		if n == "" {
			continue
		}
		for _, ln := range lines(pdf, n, width, "", 7.8) {
			if y > ph-bottom {
				pdf.AddPage()
				y = 12
			}
			pdf.SetXY(L, y)
			cell(pdf, width, 3.9, ln, "", 7.8, "L", false, "")
			y += 3.9
		}
		y += 1.5
	}
	pdf.SetTitle(r.Title, true)
	if pdf.Err() {
		return pdf.Error()
	}
	return pdf.Output(w)
}

var errNoPDF = errors.New("pdf failed")
