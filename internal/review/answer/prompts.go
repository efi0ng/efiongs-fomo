package answer

import (
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

var (
	planKey  = regexp.MustCompile(`^([a-z]+-\d+)-`)
	stepName = regexp.MustCompile(`^Step \d+\b`)
	fence    = regexp.MustCompile("^(`{3,})")
)

// templateOf is the first fenced block under heading in text: the lines between a line of three or more backticks and the
// next line of exactly those backticks.
func templateOf(text, heading string) (string, bool) {
	start := strings.Index(text, heading)
	if start < 0 {
		return "", false
	}
	lines := strings.Split(text[start:], "\n")
	for i := 0; i < len(lines); i++ {
		open := fence.FindString(lines[i])
		if open == "" {
			continue
		}
		for j := i + 2; j < len(lines); j++ {
			if strings.TrimRight(lines[j], " \t\r") == open {
				return strings.Join(lines[i+1:j], "\n") + "\n", true
			}
		}
	}
	return "", false
}

// fill is template with each blank replaced in one pass: a value that holds a blank is not filled again. Every blank must be
// in the template.
func fill(template string, values map[string]string) (string, error) {
	for _, blank := range blanks {
		if !strings.Contains(template, blank) {
			return "", notRun{public: reasonBlank(blank)}
		}
	}
	quoted := make([]string, len(blanks))
	for i, blank := range blanks {
		quoted[i] = regexp.QuoteMeta(blank)
	}
	return regexp.MustCompile(strings.Join(quoted, "|")).ReplaceAllStringFunc(template, func(blank string) string { return values[blank] }), nil
}

// Plans is Linear as the job reads it: an issue with its sub-issues.
type Plans interface {
	Show(id string) (*linear.Object, error)
}

func object(v any) *linear.Object { o, _ := v.(*linear.Object); return o }

func text(o *linear.Object, key string) string { s, _ := o.Get(key).(string); return s }

// planTexts is the plan's description and each step's title and description, from Linear.
func planTexts(plans Plans, plan string) (description, steps string, err error) {
	found := planKey.FindStringSubmatch(plan)
	if found == nil {
		return "", "", notRun{public: reasonSlug}
	}
	shown, err := plans.Show(strings.ToUpper(found[1]))
	if err != nil || shown == nil {
		return "", "", notRun{public: reasonLinear, log: errText(err)}
	}
	var parts []string
	nodes, _ := object(shown.Get("children")).Get("nodes").([]any)
	for _, n := range nodes {
		child := object(n)
		if child == nil || !stepName.MatchString(text(child, "title")) {
			continue
		}
		full, err := plans.Show(text(child, "identifier"))
		if err != nil || full == nil {
			return "", "", notRun{public: reasonLinear, log: errText(err)}
		}
		title := text(full, "title")
		if title == "" {
			title = text(child, "title")
		}
		parts = append(parts, text(child, "identifier")+" "+title+"\n\n"+strings.TrimSpace(text(full, "description")))
	}
	steps = strings.Join(parts, "\n\n+++\n\n")
	if steps == "" {
		steps = "(the plan has no steps)"
	}
	return strings.TrimSpace(text(shown, "description")), steps, nil
}

func errText(err error) string {
	if err == nil {
		return "no issue"
	}
	return err.Error()
}

// buildPrompts is the review prompt and the triage prompt: the repository's templates (its default branch's file), the
// plan's issue and steps, and the sentence about the progress log. Nothing of the request but the plan reaches them.
func buildPrompts(plans Plans, plan, branch, templates, log string) (review, triage string, err error) {
	r, ok := templateOf(templates, reviewHeading)
	if !ok {
		return "", "", notRun{public: reasonTemplate(reviewHeading)}
	}
	t, ok := templateOf(templates, triageHeading)
	if !ok {
		return "", "", notRun{public: reasonTemplate(triageHeading)}
	}
	description, steps, err := planTexts(plans, plan)
	if err != nil {
		return "", "", err
	}
	review, err = fill(r, map[string]string{blanks[0]: branch, blanks[1]: description, blanks[2]: steps, blanks[3]: log})
	return review, t, err
}
