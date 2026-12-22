package linear

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// Advisory is one record of a dependency check's file: the advisory's id, the package it is in and the tool that found it.
type Advisory struct {
	ID      string `json:"id"`
	Package string `json:"package"`
	Tool    string `json:"tool"`
	Detail  string `json:"detail"`
}

// AdvisoryOptions say where the advisories of a file are filed: the team, the label a new issue gets (none when empty) and the
// language each tool's issue is titled with ("Deal with <language> dependency advisories").
type AdvisoryOptions struct {
	Team, Label string
	Languages   map[string]string
	Now         func() time.Time
}

// DefaultLanguages are the tools whose language is known.
var DefaultLanguages = map[string]string{"govulncheck": "Go"}

// FileAdvisories files the advisories in file that no open issue of the team names: an advisory is named when its id is in the
// title, description or first 50 comments of an open issue. The rest go, tool by tool, as a comment on the open issue titled
// "Deal with <language> dependency advisories" (its date left out of the match), or else into a new Backlog issue with that
// title and the day's date. Nothing is written when nothing is new.
func (c *Client) FileAdvisories(file string, o AdvisoryOptions, env *Env) (*Result, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var found []Advisory
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, failf("%s is not a JSON list of advisories: %v", file, err)
	}
	if len(found) == 0 {
		return filingResult(nil), nil
	}
	for i, a := range found {
		if a.ID == "" {
			return nil, failf("%s: record %d has no id", file, i+1)
		}
		if _, err := o.title(a); err != nil {
			return nil, err
		}
	}
	issues, err := c.List(ListOptions{Team: o.Team, OpenOnly: true, AllPages: true, Full: true}, env)
	if err != nil {
		return nil, err
	}
	known := strings.Builder{}
	for _, i := range issues {
		known.WriteString(issueText(asObject(i)))
		known.WriteString("\n")
	}
	var lines, languages []string // one issue per language, whatever tools found its advisories
	fresh := map[string][]Advisory{}
	for _, a := range found {
		if named(a.ID, known.String()) {
			lines = append(lines, fmt.Sprintf("%s (%s) already has an open issue", a.ID, a.Package))
			continue
		}
		language := o.Languages[o.tool(a)]
		if _, ok := fresh[language]; !ok {
			languages = append(languages, language)
		}
		fresh[language] = append(fresh[language], a)
		known.WriteString(a.ID + "\n")
	}
	for _, language := range languages {
		l, err := o.file(c, issues, language, fresh[language], env)
		if err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	return filingResult(lines), nil
}

func filingResult(lines []string) *Result {
	text := strings.Join(lines, "\n")
	if text == "" {
		text = "No advisories to file."
	}
	r := NewObject()
	r.Set("lines", stringList(lines))
	return &Result{r, text}
}

func (o AdvisoryOptions) file(c *Client, issues []any, language string, found []Advisory, env *Env) (string, error) {
	start := titleStart(language)
	ids := make([]string, len(found))
	for i, a := range found {
		ids[i] = a.ID
	}
	list := o.advisoryList(found)
	for _, i := range issues {
		issue := asObject(i)
		if isAdvisoryTitle(text(issue.Get("title")), start) {
			body := "New advisories. " + list
			if _, err := c.Comment(text(issue.Get("identifier")), &body, nil); err != nil {
				return "", err
			}
			return fmt.Sprintf("added %s to %s", strings.Join(ids, ", "), text(issue.Get("identifier"))), nil
		}
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	title := start + " " + now().UTC().Format("2006-01-02")
	description := list + "\n\nRaise each to a fixed version, or say why it stays."
	opts := CreateOptions{Team: o.Team, Title: title, Description: &description, Status: "Backlog"}
	if o.Label != "" {
		opts.Labels = []string{o.Label}
	}
	if _, err := c.Create(opts, env); err != nil {
		return "", err
	}
	return fmt.Sprintf("created '%s' in Backlog: %s", title, strings.Join(ids, ", ")), nil
}

// tool is the one that found the advisory; a record that names none is a Go advisory when its id says so.
func (o AdvisoryOptions) tool(a Advisory) string {
	if a.Tool != "" {
		return a.Tool
	}
	if strings.HasPrefix(a.ID, "GO-") {
		return "govulncheck"
	}
	return ""
}

// title is the start of the issue title of an advisory's tool, or a usage error naming the tool whose language is not set.
func (o AdvisoryOptions) title(a Advisory) (string, error) {
	tool := o.tool(a)
	language, ok := o.Languages[tool]
	if !ok {
		return "", failf("the language of tool %q (advisory %s) is not set: give --language %s=LANGUAGE", tool, a.ID, tool)
	}
	return titleStart(language), nil
}

func titleStart(language string) string { return "Deal with " + language + " dependency advisories" }

// advisoryList says only what the records carry: the id, the package, the tool and its detail.
func (o AdvisoryOptions) advisoryList(found []Advisory) string {
	var b strings.Builder
	b.WriteString("Found by the dependency check at submit.\n")
	for _, a := range found {
		fmt.Fprintf(&b, "\n- %s: `%s` (%s) %s", a.ID, a.Package, o.tool(a), a.Detail)
	}
	return b.String()
}

var datedSuffix = regexp.MustCompile(`^ \d{4}-\d{2}-\d{2}$`)

// isAdvisoryTitle is whether title is the advisory issue's own: start exactly, or start and a day.
func isAdvisoryTitle(title, start string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(title), start)
	return ok && (rest == "" || datedSuffix.MatchString(rest))
}

// issueText is what an issue says: title, description and the first 50 comments.
func issueText(issue *Object) string {
	str := func(v any) string { s, _ := v.(string); return s } // a null description is no text
	parts := []string{str(issue.Get("title")), str(issue.Get("description"))}
	for _, c := range nodes(issue.Get("comments")) {
		parts = append(parts, str(asObject(c).Get("body")))
	}
	return strings.Join(parts, "\n")
}

// named is whether body names the advisory, not merely a longer id that holds it: the id has no id character on either side.
func named(id, body string) bool {
	return regexp.MustCompile(`(?:^|[^\w-])` + regexp.QuoteMeta(id) + `(?:[^\w-]|$)`).MatchString(body)
}
