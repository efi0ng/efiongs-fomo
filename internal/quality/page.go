package quality

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	wrap                     = 30 // a longer cell wraps
	width, height            = 640, 190
	left, right, top, bottom = 62, 18, 14, 34
	maxBar                   = 40
)

const style = `
:root { color-scheme: light dark; --bg: #fff; --fg: #1d2330; --muted: #5b6577; --rule: #d5dae3; --accent: #1f5fbf; --band: #f3f5f9; }
@media (prefers-color-scheme: dark) { :root { --bg: #14171d; --fg: #e4e8ef; --muted: #9aa5b8; --rule: #353c4a; --accent: #6aa4ff; --band: #1c2029; } }
body { background: var(--bg); color: var(--fg); font: 14px/1.45 system-ui, sans-serif; margin: 1.5rem auto; max-width: 78rem; padding: 0 1rem; }
h1 { font-size: 1.4rem; } h2 { font-size: 1.1rem; margin-top: 2rem; } h3 { font-size: 1rem; }
.meta, .note { color: var(--muted); margin: .2rem 0; }
.charts { display: flex; flex-wrap: wrap; gap: 1rem; }
figure { margin: 0; flex: 1 1 24rem; max-width: 40rem; } figcaption { font-weight: 600; } figcaption small { color: var(--muted); font-weight: 400; }
svg { width: 100%; height: auto; } svg text { fill: var(--muted); font-size: 15px; } svg .rule { stroke: var(--rule); } svg .accent { stroke: var(--accent); }
svg .fill { fill: var(--accent); } svg .line { fill: none; stroke-width: 2; }
.scroll { overflow-x: auto; } table { border-collapse: collapse; font-size: 12.5px; margin: .4rem 0; }
th, td { padding: .15rem .6rem; border-bottom: 1px solid var(--rule); white-space: nowrap; text-align: right; }
td.wrap { white-space: normal; min-width: 16rem; }
th:first-child, td:first-child { text-align: left; } tbody tr:nth-child(even) { background: var(--band); }
summary { cursor: pointer; margin: .4rem 0; }
`

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;")

// escape is Python's html.escape.
func escape(s string) string { return escaper.Replace(s) }

func tag(name, content string, attrs ...string) string {
	var a strings.Builder
	for i := 0; i+1 < len(attrs); i += 2 {
		fmt.Fprintf(&a, ` %s="%s"`, attrs[i], escape(attrs[i+1]))
	}
	return fmt.Sprintf("<%s%s>%s</%s>", name, a.String(), content, name)
}

func td(text string) string {
	if utf8.RuneCountInString(text) > wrap {
		return tag("td", escape(text), "class", "wrap")
	}
	return tag("td", escape(text))
}

func htmlTable(t Table) string {
	var head, body strings.Builder
	for _, h := range t.Headers {
		head.WriteString(tag("th", escape(h)))
	}
	for _, row := range t.Rows {
		body.WriteString("<tr>")
		for _, v := range row {
			body.WriteString(td(cell(v)))
		}
		body.WriteString("</tr>")
	}
	html := tag("div", fmt.Sprintf("<table><thead><tr>%s</tr></thead><tbody>%s</tbody></table>", head.String(), body.String()), "class", "scroll")
	if t.Fold == "" {
		return html
	}
	return tag("details", tag("summary", fmt.Sprintf("%s: %d rows", escape(t.Fold), len(t.Rows)))+html)
}

// point is one chart point: a day (as days from a fixed epoch, so a gap in the days stays a gap) and its value.
type point struct {
	day int
	v   float64
}

type series struct {
	title, unit string
	bars        bool
	points      []point
}

func dayNumber(day string) int { return int(parseDay(day).Unix() / 86400) }

func dayText(n int) string { return time.Unix(int64(n)*86400, 0).UTC().Format(time.DateOnly) }

func newSeries(title, unit string, bars bool, days []Period, pick func(Period) *Num) series {
	s := series{title: title, unit: unit, bars: bars}
	for _, d := range days {
		if v := pick(d); v != nil {
			s.points = append(s.points, point{dayNumber(d.Key), v.F})
		}
	}
	return s
}

// chart is an SVG of the points over the days first..last, x by date, y labelled with its range.
func chart(s series, first, last int) string {
	caption := fmt.Sprintf("%s <small>(%s)</small>", escape(s.title), escape(s.unit))
	if len(s.points) == 0 {
		return tag("figure", tag("figcaption", caption)+tag("p", "no data", "class", "note"))
	}
	lowV, highV := s.points[0].v, s.points[0].v
	for _, p := range s.points {
		lowV, highV = math.Min(lowV, p.v), math.Max(highV, p.v)
	}
	if s.bars {
		lowV = 0
	}
	if highV == lowV {
		highV = lowV + 1
	}
	span := float64(max(last-first, 1))
	pw, ph := float64(width-left-right), float64(height-top-bottom)
	bar := 0.0
	if s.bars {
		bar = math.Min(math.Max(float64(pw/(span+1)*0.7), 2), maxBar)
	}
	reach := pw - bar // a bar is centred on its date: the end bars stay inside the plot
	x := func(day int) float64 {
		return float64(left) + float64(bar/2) + float64(float64(day-first)/span*reach)
	}
	y := func(v float64) float64 { return float64(top) + float64((1-(v-lowV)/(highV-lowV))*ph) }

	var parts strings.Builder
	for _, v := range []float64{lowV, highV} {
		fmt.Fprintf(&parts, `<line class="rule" x1="%d" x2="%d" y1="%.1f" y2="%.1f"/><text x="%d" y="%.1f" text-anchor="end">%s</text>`,
			left, width-right, y(v), y(v), left-6, y(v)+4, escape(pyG(v)))
	}
	for _, e := range []struct {
		day    int
		anchor string
	}{{first, "start"}, {last, "end"}} {
		fmt.Fprintf(&parts, `<text x="%.1f" y="%d" text-anchor="%s">%s</text>`, x(e.day), height-10, e.anchor, dayText(e.day))
	}
	if s.bars {
		for _, p := range s.points {
			fmt.Fprintf(&parts, `<rect class="fill" x="%.1f" y="%.1f" width="%.1f" height="%.1f"><title>%s: %s</title></rect>`,
				x(p.day)-bar/2, y(p.v), bar, y(lowV)-y(p.v), dayText(p.day), escape(pyG(p.v)))
		}
	} else {
		var runs [][]point
		var current []point
		for _, p := range s.points { // a missing day breaks the line
			if len(current) > 0 && p.day-current[len(current)-1].day > 1 {
				runs = append(runs, current)
				current = nil
			}
			current = append(current, p)
		}
		runs = append(runs, current)
		for _, run := range runs {
			if len(run) > 1 {
				coords := make([]string, len(run))
				for i, p := range run {
					coords[i] = fmt.Sprintf("%.1f,%.1f", x(p.day), y(p.v))
				}
				fmt.Fprintf(&parts, `<polyline class="line accent" points="%s"/>`, strings.Join(coords, " "))
			}
		}
		for _, p := range s.points {
			fmt.Fprintf(&parts, `<circle class="fill" cx="%.1f" cy="%.1f" r="3"><title>%s: %s</title></circle>`,
				x(p.day), y(p.v), dayText(p.day), escape(pyG(p.v)))
		}
	}
	label := fmt.Sprintf("%s, %s, %s to %s", s.title, s.unit, dayText(first), dayText(last))
	svg := fmt.Sprintf(`<svg viewBox="0 0 %d %d" role="img" aria-label="%s">%s</svg>`, width, height, escape(label), parts.String())
	return tag("figure", tag("figcaption", caption)+svg)
}

// charts are the three charts over the day table, or a line saying why there are none (fewer than two days).
func charts(days []Period) string {
	if len(days) < 2 {
		plural := "s"
		if len(days) == 1 {
			plural = ""
		}
		return tag("p", fmt.Sprintf("no charts: %d day%s in the last %d", len(days), plural, Days), "class", "note")
	}
	first, last := dayNumber(days[0].Key), dayNumber(days[len(days)-1].Key)
	all := []series{
		newSeries("Tests on master", "test functions", false, days, func(p Period) *Num {
			if p.TestsOnMaster == nil {
				return nil
			}
			return IntNum(*p.TestsOnMaster)
		}),
		newSeries("Plans landed", "plans per day", true, days, func(p Period) *Num { return IntNum(p.Plans) }),
		newSeries("Median green suite", "seconds", false, days, func(p Period) *Num { return p.GreenSuite }),
	}
	var out strings.Builder
	for _, s := range all {
		out.WriteString(chart(s, first, last))
	}
	return tag("div", out.String(), "class", "charts")
}

func block(item any) string {
	switch t := item.(type) {
	case Table:
		return htmlTable(t)
	case Heading:
		return tag("h2", escape(string(t)))
	case Subheading:
		return tag("h3", escape(string(t)))
	case string:
		if t == "" {
			return ""
		}
		return tag("p", escape(t), "class", "note")
	}
	return ""
}

// Page is the whole report as one self-contained HTML page (inline CSS and SVG, no script, no outside request, light and
// dark); made is the day it is made.
func (r *Report) Page(made string) string {
	sources := r.Sources()
	title, rest := sources[0], sources[1:]
	lastRun := r.LastRun
	if lastRun == "" {
		lastRun = "-"
	}
	until := r.Until
	if until == "" {
		until = "-"
	}
	meta := []string{"made " + made, "last run read " + lastRun, "until " + until}
	body := []string{tag("h1", escape(title)), tag("p", escape(strings.Join(meta, " | ")), "class", "meta")}
	for _, line := range rest {
		body = append(body, tag("p", escape(line), "class", "meta"))
	}
	body = append(body, charts(r.Days))
	for _, item := range r.Items() {
		body = append(body, block(item))
	}
	var kept []string
	for _, b := range body {
		if b != "" {
			kept = append(kept, b)
		}
	}
	return `<!DOCTYPE html>` + "\n" + `<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">` +
		fmt.Sprintf(`<title>%s</title><style>%s</style></head><body>`, escape(title), style) + "\n" + strings.Join(kept, "\n") + "\n</body></html>\n"
}
