package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cardtext"
)

const invariantsUsage = "usage: map-check invariants verify|apply --card CARD --decisions FILE --principles CARD [--root DIR] | pending [--root DIR] CARD"

// invariants is `map-check invariants`: it checks the decisions of the invariant audit against the repository and
// applies the ones that hold, and says whether a card's list is waiting to be judged. CARD paths are read as given;
// --root is the repository the reasons are looked up in.
func invariants(args []string, out io.Writer) (int, error) {
	if len(args) == 0 {
		return 0, fmt.Errorf("%s", invariantsUsage)
	}
	flags := flag.NewFlagSet("invariants "+args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	root := flags.String("root", ".", "repository root")
	card := flags.String("card", "", "the card whose list is judged")
	decisions := flags.String("decisions", "", "the decision blocks")
	principles := flags.String("principles", "", "the principles card")
	if err := flags.Parse(args[1:]); err != nil {
		return 0, fmt.Errorf("invariants: %v\n%s", err, invariantsUsage)
	}
	switch args[0] {
	case "pending":
		if flags.NArg() != 1 {
			return 0, fmt.Errorf("invariants pending needs one CARD\n%s", invariantsUsage)
		}
		return pending(*root, flags.Arg(0), out)
	case "verify", "apply":
		if *card == "" || *decisions == "" || *principles == "" || flags.NArg() > 0 {
			return 0, fmt.Errorf("invariants %s needs --card, --decisions and --principles\n%s", args[0], invariantsUsage)
		}
		return judgeCard(args[0] == "apply", *root, *card, *decisions, *principles, out)
	}
	return 0, fmt.Errorf("unknown invariants command %q\n%s", args[0], invariantsUsage)
}

// verdict is what the decisions do to a card's list.
type verdict struct {
	problems   []string // what stays or what makes the file unusable, each naming its rule
	structural bool     // the file as a whole is refused: nothing is applied
	report     []string // each removed or rewritten line, with its decision and reason
	text       string   // the card as it becomes
}

func judgeCard(apply bool, root, cardPath, decisionsPath, principlesPath string, out io.Writer) (int, error) {
	original, err := os.ReadFile(cardPath)
	if err != nil {
		return 0, err
	}
	decided, err := readText(decisionsPath)
	if err != nil {
		return 0, err
	}
	principles, err := readText(principlesPath)
	if err != nil {
		return 0, err
	}
	body := strings.ReplaceAll(strings.ReplaceAll(string(original), "\r\n", "\n"), "\r", "\n")
	r, err := newReasons(root, filepath.Base(cardPath), body, principles)
	if err != nil {
		return 0, err
	}
	v := judgeList(r, body, decided)
	if apply {
		for _, line := range v.report {
			fmt.Fprintf(out, "invariants: %s\n", line)
		}
	}
	for _, problem := range v.problems {
		fmt.Fprintf(out, "invariants: %s\n", problem)
	}
	fmt.Fprintf(out, "invariants: %d problem(s)\n", len(v.problems))
	if apply && !v.structural && v.text != body {
		text := v.text
		if strings.Contains(string(original), "\r\n") {
			text = strings.ReplaceAll(text, "\n", "\r\n")
		}
		if err := os.WriteFile(cardPath, []byte(text), 0o644); err != nil {
			return 0, err
		}
	}
	if len(v.problems) > 0 {
		return 1, nil
	}
	return 0, nil
}

// judgeList checks every rule's decision and works out the card with the lines whose rules all hold applied.
func judgeList(r reasons, body, decided string) verdict {
	header, items := cardtext.InvariantList(body)
	v := verdict{text: body}
	found, err := parseDecisions(decided)
	if err != nil {
		return verdict{text: body, structural: true, problems: []string{"decisions: " + err.Error()}}
	}
	byLine, structural := arrange(found, len(items))
	if len(structural) > 0 {
		return verdict{text: body, structural: true, problems: structural}
	}
	edits := map[int]string{} // item index to its new text, "" when it goes
	var moves []string
	for i, item := range items {
		group := byLine[i+1]
		ok := true
		for _, d := range group {
			reason := r.check(d)
			if reason == "" && d.words != "" && !strings.Contains(strings.ToLower(normSpace(item.Text)), strings.ToLower(normSpace(d.words))) {
				reason = fmt.Sprintf("its first words %q are not those of line %d", d.words, i+1)
			}
			if reason != "" {
				ok = false
				v.problems = append(v.problems, fmt.Sprintf("rule %s stays (%s): %s", d.label(), d.decided, reason))
			}
		}
		if !ok {
			continue
		}
		var kept, notes []string
		for _, d := range group {
			if d.decided == "KEEP" {
				kept = append(kept, strings.TrimSpace(d.fields["text"]))
			}
			if move := strings.TrimSpace(d.fields["move"]); move != "" && move != "-" {
				moves = append(moves, move)
			}
			notes = append(notes, fmt.Sprintf("rule %s %s: %s", d.label(), d.decided, reasonOf(d)))
		}
		edits[i] = strings.Join(kept, " ")
		verb := "removed"
		if len(kept) > 0 {
			verb = "rewritten, now: " + edits[i]
		}
		v.report = append(v.report, fmt.Sprintf("line %d %s\n  was: %s\n  %s", i+1, verb, item.Text, strings.Join(notes, "\n  ")))
	}
	if len(edits) > 0 {
		v.text = rewriteList(body, header, items, edits, moves)
	}
	return v
}

// reasonOf is the reason a decision gives: its because, or its risk for the two decisions whose because is "see risk".
func reasonOf(d decision) string {
	if d.decided == "NO-IMPACT" || d.decided == "KEEP" {
		return d.fields["risk"]
	}
	return d.fields["because"]
}

var bulletPrefixRe = regexp.MustCompile(`^[ \t]+[*-] +`)

// rewriteList is the card with each edited item replaced by its new text (removed when "") and the `move` texts under
// Gotchas. A list that loses every item is omitted, and a Quality section left empty says "None known".
func rewriteList(body string, header int, items []cardtext.Item, edits map[int]string, moves []string) string {
	lines := strings.Split(body, "\n")
	removed := 0
	for _, text := range edits {
		if text == "" {
			removed++
		}
	}
	if removed == len(items) {
		lines = omitList(lines, header, items[len(items)-1].Last)
	} else {
		for i := len(items) - 1; i >= 0; i-- {
			text, edited := edits[i]
			if !edited {
				continue
			}
			var replacement []string
			if text != "" {
				replacement = []string{bulletPrefixRe.FindString(lines[items[i].First]) + text}
			}
			lines = append(lines[:items[i].First], append(replacement, lines[items[i].Last+1:]...)...)
		}
	}
	lines = fillEmpty(lines, "Quality", []string{"None known"})
	for _, move := range moves {
		lines = addToGotchas(lines, "* "+move)
	}
	return strings.Join(lines, "\n")
}

// omitList drops the list's lines, header to last, and the blank lines after them; a heading keeps one blank line before it.
func omitList(lines []string, header, last int) []string {
	end := last + 1
	for end < len(lines) && lines[end] == "" {
		end++
	}
	rest := lines[end:]
	if len(rest) > 0 && strings.HasPrefix(rest[0], "## ") && header > 0 && lines[header-1] != "" {
		rest = append([]string{""}, rest...)
	}
	return append(lines[:header:header], rest...)
}

// fillEmpty puts content in a section that holds only blank lines and comments.
func fillEmpty(lines []string, name string, content []string) []string {
	start, end := sectionBounds(lines, name)
	if start < 0 || strings.TrimSpace(commentRe.ReplaceAllString(strings.Join(lines[start:end], "\n"), "")) != "" {
		return lines
	}
	body := content
	if end < len(lines) {
		body = append(body, "")
	} else if lines[len(lines)-1] == "" {
		body = append(body, "")
	}
	return append(lines[:start:start], append(body, lines[end:]...)...)
}

var placeholderRe = regexp.MustCompile(`^(None known|Not assessed)\.?$`)

// addToGotchas puts a bullet last in the Gotchas section, in place of its "None known" or "Not assessed" line.
func addToGotchas(lines []string, bullet string) []string {
	start, end := sectionBounds(lines, "Gotchas")
	if start < 0 {
		return lines
	}
	last := end
	for last > start && strings.TrimSpace(lines[last-1]) == "" {
		last--
	}
	rest := lines[last:]
	if last-start == 1 && placeholderRe.MatchString(strings.TrimSpace(lines[start])) {
		last--
	}
	return append(lines[:last:last], append([]string{bullet}, rest...)...)
}

// pending says whether the card's list has changed since the newest commit with a `Card-invariants-judged:` line for
// it, as that commit left it. A card with no list is never pending.
func pending(root, card string, out io.Writer) (int, error) {
	name := filepath.Base(card)
	today, err := invariantsAt(root, "", name)
	if err != nil {
		return 0, err
	}
	answer := len(today) > 0
	if answer {
		judged, err := newestTrailer(root, "Card-invariants-judged")
		if err != nil {
			return 0, err
		}
		if review, ok := judged[name]; ok {
			then, err := invariantsAt(root, review.Commit, name)
			answer = err != nil || !sameLines(then, today)
		}
	}
	if answer {
		fmt.Fprintln(out, "pending")
	} else {
		fmt.Fprintln(out, "not pending")
	}
	return 0, nil
}

// invariantsAt is the card's invariants on disk (ref ""), else at ref; an error when the card is not there.
func invariantsAt(root, ref, name string) ([]string, error) {
	files, err := cardtext.Read(root, ref)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if file.Name == name {
			return cardtext.Invariants(file.Text), nil
		}
	}
	return nil, fmt.Errorf("%s is not a card of %s", name, root)
}

func sameLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
