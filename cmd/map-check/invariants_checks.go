package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/cardtext"
)

// reasons checks each decision's reason against the repository: the decision says why a rule may go (or what it
// becomes), and a reason that cannot be found is no reason. Whether a true reason is a good one is not checked.
type reasons struct {
	root       string
	card       string            // the audited card's file name
	body       string            // its text, for the earlier work a KEEP names
	cards      map[string]string // the other cards by file name, white space and code marks normalised
	principles map[string]string // each principle's title as normTitle writes it, to the title as written
}

func newReasons(root, cardName, cardBody, principlesText string) (reasons, error) {
	files, err := cardtext.Read(root, "")
	if err != nil {
		return reasons{}, err
	}
	r := reasons{root: root, card: cardName, body: cardBody, cards: map[string]string{}, principles: map[string]string{}}
	for _, file := range files {
		if file.Name != cardName {
			r.cards[file.Name] = normSpace(file.Text)
		}
	}
	for _, m := range principleRe.FindAllStringSubmatch(principlesText, -1) {
		if !strings.HasSuffix(strings.TrimSpace(m[1]), ":") {
			r.principles[normTitle(m[1])] = strings.TrimSpace(m[1])
		}
	}
	return r, nil
}

var (
	principleRe = regexp.MustCompile(`(?m)^[ \t]*[*-] +\*\*([^*\n]+)\*\*`)
	boldRe      = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	quoteRe     = regexp.MustCompile(`“([^”]+)”|"([^"]+)"`)
	tickedRe    = regexp.MustCompile("`([^`]+)`")
	levelRe     = regexp.MustCompile(`\b(HIGH|MEDIUM|LOW)\b`)
	hashRe      = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
	issueKeyRe  = regexp.MustCompile(`\b[A-Z][A-Z0-9]+-[0-9]+\b`)
	identRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
	sentenceRe  = regexp.MustCompile(`[.!?]["')\]]*\s+\S`)
)

const (
	keepWords     = 20
	quoteWordsMin = 3
)

// normSpace collapses white space and drops code marks, so a quote matches a card wrapped or marked up differently.
func normSpace(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "`", "")), " ")
}

// normTitle is a principle's title for comparison: no bold or quote marks, no closing full stop, any case.
func normTitle(s string) string {
	s = strings.NewReplacer("*", "", "“", "", "”", "", `"`, "", "'", "", "`", "").Replace(s)
	return strings.ToLower(strings.TrimRight(normSpace(s), ". "))
}

// check is "" when the decision's reason holds, else why not.
func (r reasons) check(d decision) string {
	switch d.decided {
	case "COVERED":
		return r.covered(d.fields["because"])
	case "BEHAVIOUR":
		return r.behaviour(d.fields["because"])
	case "RECORDED":
		return r.recorded(d.fields["because"])
	case "NO-IMPACT":
		return r.noImpact(d.fields["risk"])
	case "KEEP":
		return r.keep(d.fields["risk"], d.fields["text"])
	}
	return fmt.Sprintf("decision %q is none of COVERED, BEHAVIOUR, RECORDED, NO-IMPACT, KEEP", d.decided)
}

func (r reasons) covered(because string) string {
	candidates := []string{because}
	for _, re := range []*regexp.Regexp{boldRe, quoteRe} {
		for _, m := range re.FindAllStringSubmatch(because, -1) {
			candidates = append(candidates, strings.Join(m[1:], ""))
		}
	}
	for _, c := range candidates {
		if _, ok := r.principles[normTitle(c)]; ok {
			return ""
		}
	}
	return "the quoted title is no principle on the principles card"
}

func (r reasons) behaviour(because string) string {
	paths, names := r.pathsAndNames(because)
	if len(paths) == 0 {
		return "names no path that exists in the repository"
	}
	if len(names) == 0 {
		return "names no function or test (put it in backticks)"
	}
	var code strings.Builder
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return "cannot read " + p
		}
		code.Write(data)
		code.WriteByte('\n')
	}
	for _, name := range names {
		short := name[strings.LastIndex(name, ".")+1:]
		if !regexp.MustCompile(`\b` + regexp.QuoteMeta(short) + `\b`).MatchString(code.String()) {
			return fmt.Sprintf("%s is not in the named file(s)", name)
		}
	}
	return ""
}

// pathsAndNames are the files of the repository a reason names, and the functions or tests it names: those in
// backticks, else the word right after the first path. A `path:name` or `path::name` token is both.
func (r reasons) pathsAndNames(because string) (paths, names []string) {
	trim := func(s string) string { return strings.Trim(s, "`\"'“”,;.()[] ") }
	// trimPath keeps the dot a path may start with (`.github/...`); the full stop after a path still goes.
	trimPath := func(s string) string {
		return strings.TrimLeft(strings.TrimRight(s, "`\"'“”,;.()[] "), "`\"'“”,;()[] ")
	}
	asFile := func(s string) (string, bool) {
		if s == "" || filepath.IsAbs(s) || strings.HasPrefix(filepath.Clean(s), "..") {
			return "", false
		}
		full := filepath.Join(r.root, filepath.FromSlash(s))
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			return full, true
		}
		return "", false
	}
	// classify returns the file a token is, and the name after a `path:` or `path::` when it has one.
	classify := func(tok string) (file, name string) {
		tok = trimPath(tok)
		if f, ok := asFile(tok); ok {
			return f, ""
		}
		if left, right, ok := strings.Cut(tok, ":"); ok {
			if f, ok := asFile(trimPath(left)); ok {
				return f, strings.TrimLeft(trim(right), ":")
			}
		}
		return "", ""
	}
	fields := strings.Fields(strings.ReplaceAll(because, ",", " "))
	after := ""
	for i, tok := range fields {
		file, name := classify(tok)
		if file == "" {
			continue
		}
		paths = append(paths, file)
		if name != "" && identRe.MatchString(name) {
			names = append(names, name)
		}
		if after == "" && i+1 < len(fields) {
			after = trim(fields[i+1])
		}
	}
	ticked := []string{}
	for _, m := range tickedRe.FindAllStringSubmatch(because, -1) {
		if file, _ := classify(m[1]); file == "" && identRe.MatchString(trim(m[1])) {
			ticked = append(ticked, trim(m[1]))
		}
	}
	switch {
	case len(ticked) > 0:
		names = append(names, ticked...)
	case len(names) == 0 && identRe.MatchString(after):
		names = append(names, after)
	}
	return paths, names
}

func (r reasons) recorded(because string) string {
	var named []string
	for _, tok := range strings.Fields(strings.NewReplacer("`", " ", ",", " ", "(", " ", ")", " ").Replace(because)) {
		name := filepath.Base(strings.Trim(tok, "\"'“”.;:"))
		if !strings.HasSuffix(name, ".md") {
			continue
		}
		if name == r.card {
			return "names this card, which is no record of itself"
		}
		if _, ok := r.cards[name]; ok {
			named = append(named, name)
		}
	}
	if len(named) == 0 {
		return "names no other card of the map"
	}
	quotes := 0
	for _, m := range quoteRe.FindAllStringSubmatch(because, -1) {
		quote := normSpace(strings.Join(m[1:], ""))
		if len(strings.Fields(quote)) < quoteWordsMin {
			continue
		}
		quotes++
		if !onAny(r.cards, named, quote) {
			return fmt.Sprintf("the quote %q is not on %s", quote, strings.Join(named, ", "))
		}
	}
	if quotes == 0 {
		return fmt.Sprintf("quotes no sentence of at least %d words", quoteWordsMin)
	}
	return ""
}

func onAny(cards map[string]string, names []string, quote string) bool {
	for _, name := range names {
		if strings.Contains(cards[name], quote) {
			return true
		}
	}
	return false
}

func (r reasons) noImpact(risk string) string {
	listed, problem := r.rated(risk)
	if problem != "" {
		return problem
	}
	for _, p := range listed {
		if p.level != "LOW" {
			return fmt.Sprintf("principle %q is rated %s, not LOW", p.title, p.level)
		}
	}
	return ""
}

func (r reasons) keep(risk, text string) string {
	listed, problem := r.rated(risk)
	if problem != "" {
		return problem
	}
	raised := false
	for _, p := range listed {
		raised = raised || p.level == "MEDIUM" || p.level == "HIGH"
	}
	switch {
	case !raised:
		return "no principle is rated MEDIUM or HIGH"
	case !r.namesEarlierWork(risk):
		return "names no earlier work that exists (a commit, or a quote of the card's Removed or Gotchas)"
	}
	return keptText(text)
}

// keptText is "" for one sentence of at most 20 words with no issue key.
func keptText(text string) string {
	text = strings.TrimSpace(text)
	switch {
	case text == "" || text == "-":
		return "has no text to keep"
	case len(strings.Fields(text)) > keepWords:
		return fmt.Sprintf("the text is more than %d words", keepWords)
	case sentenceRe.MatchString(text):
		return "the text is more than one sentence"
	case issueKeyRe.MatchString(text):
		return "the text holds an issue key"
	}
	return ""
}

type rating struct{ title, level string }

// rated reads the principles a risk lists, each as `**Title**` followed by its level (HIGH, MEDIUM or LOW) before
// the next title. `none`, `-` or nothing lists none. A title that is no principle, or one with no level, is a
// problem.
func (r reasons) rated(risk string) ([]rating, string) {
	spans := boldRe.FindAllStringSubmatchIndex(risk, -1)
	var listed []rating
	for i, span := range spans {
		title := risk[span[2]:span[3]]
		if levelRe.MatchString(title) && !strings.ContainsAny(title, " ") {
			continue
		}
		end := len(risk)
		if i+1 < len(spans) {
			end = spans[i+1][0]
		}
		known, ok := r.principles[normTitle(title)]
		if !ok {
			return nil, fmt.Sprintf("%q is no principle on the principles card", strings.TrimSpace(title))
		}
		level := levelRe.FindString(risk[span[1]:end])
		if level == "" {
			return nil, fmt.Sprintf("principle %q has no level (HIGH, MEDIUM or LOW)", known)
		}
		listed = append(listed, rating{known, level})
	}
	none := strings.ToLower(strings.TrimLeft(strings.TrimSpace(risk), "`\"'“ "))
	if len(listed) == 0 && !(none == "" || none == "-" || strings.HasPrefix(none, "none")) {
		return nil, "risk lists no principle by its bold title and does not say none"
	}
	return listed, ""
}

// namesEarlierWork is true when the risk holds a commit of the repository, or a quote of at least three words that
// the card's Removed or Gotchas section holds.
func (r reasons) namesEarlierWork(risk string) bool {
	for _, hash := range hashRe.FindAllString(risk, -1) {
		if command.New("git", "-C", r.root, "rev-parse", "--verify", "--quiet", hash+"^{commit}").Run() == nil {
			return true
		}
	}
	history := normSpace(sectionText(r.body, "Removed") + "\n" + sectionText(r.body, "Gotchas"))
	for _, re := range []*regexp.Regexp{quoteRe, tickedRe} {
		for _, m := range re.FindAllStringSubmatch(risk, -1) {
			quote := normSpace(strings.Join(m[1:], ""))
			if len(strings.Fields(quote)) >= quoteWordsMin && strings.Contains(history, quote) {
				return true
			}
		}
	}
	return false
}

// sectionText is the text under a card's `## name` heading, up to the next `## ` heading.
func sectionText(text, name string) string {
	lines := strings.Split(text, "\n")
	start, end := sectionBounds(lines, name)
	if start < 0 {
		return ""
	}
	return strings.Join(lines[start:end], "\n")
}

// sectionBounds are the first and end (exclusive) line of the body under `## name`, -1 when the card has no such
// section.
func sectionBounds(lines []string, name string) (int, int) {
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "## ") {
			if start >= 0 {
				return start, i
			}
			if strings.TrimSpace(line[3:]) == name {
				start = i + 1
			}
		}
	}
	if start >= 0 {
		return start, len(lines)
	}
	return -1, -1
}
