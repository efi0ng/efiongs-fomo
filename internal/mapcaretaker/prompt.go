package mapcaretaker

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cardtext"
)

const cardsHeading = "## Cards"

const wordRule = `## Word limit

A card must end at or under the limit of body words (the words after the front matter; each ` + "`[off-repo]`" + ` mark is a word),
and a new card from a split too. Prune first (step 2): drop what the code or another card already says and simplify what
takes more words than it needs. Only if the card is still over, split it (step 3). Never leave a card over the limit: if
pruning and one split cannot bring it under, undo every change to that card and report it
` + "`not finished - over the word limit`" + `.

Body words now:

`

// countYourself stands where the counts would: run it in the clone, before the first edit and after the last.
const countYourself = "not counted yet. Count them yourself, before you edit and again before you finish: run this from the clone's root where you are. " +
	"It prints `<path> <words> <limit>` for each path you give it, so give a new card's too.\n\n```\n%s\n```"

// acceptRule is the part of the first pass's prompt that the package's prompt cannot hold: the project's command, the
// rules the judge applies, and the form of a `corrected` line.
const acceptRule = `## Acceptance check

Your work on a card is accepted only if a mechanical check passes (no model: it compares the card before and after with your report):

1. Each line you removed or rewrote that is under Invariants, Avoid or Quality, or has the word never, only or must, needs its own report line
   that quotes enough of its old words to match no other line of the card: a ` + "`removed`" + ` line, or
   ` + "`<card>: corrected - \"<old words>\" - <the code place that contradicts them>`" + `.
2. Each backticked name and each number of two or more digits that left the card needs a ` + "`corrected`" + ` line that quotes it, or a place cited by a
   ` + "`removed`" + ` line that has it in its text. Otherwise put it back.
3. Each place in a ` + "`removed`" + ` or ` + "`corrected`" + ` line must be an existing file, and a name you give with it in backticks or brackets must be in that file.
4. An invariant list is left exactly as it is: a report line never excuses a change to it.

Before your final message, from the clone's root where you are, run this with the report lines you will send between the two ` + "`REPORT`" + ` lines (the
` + "`removed`, `corrected` and `simplified`" + ` lines and the verdict line; it writes no file):

` + "```" + `
%s
<your report lines>
REPORT
` + "```" + `

It prints ` + "`acceptance check: ok`" + `, or one line for each failure. Fix the card or the report until it prints ok. A card that fails is left out of
the pull request when your work is received and all your work on it is lost. The process that receives your work runs the same check on your final report.

`

// MapPrompt is the first pass's prompt: the package's prompt with the word limit's text, the acceptance command and the
// card after its last heading. acceptCommand is the command that runs the acceptance check, to the heredoc's start.
func MapPrompt(root string, s Settings, card, acceptCommand string) (string, error) {
	return mapPrompt(root, s, card, acceptCommand, nil, func(cardPath string) (string, error) {
		counts, err := Counts(root, s, []string{cardPath})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s (%d body words; the limit is %d)", cardPath, counts[cardPath].Words, counts[cardPath].Limit), nil
	})
}

// MapPromptUncounted is MapPrompt for a box where nothing of the project may run: in place of the card's count, the
// pass is given the project's command to run where it works. A rerun's dropped pull request, from, has its primer before
// the card; only the prompt carries it: the settings, the card and every judgement are the clone's.
func MapPromptUncounted(root string, s Settings, card, acceptCommand string, from *Dropped) (string, error) {
	return mapPrompt(root, s, card, acceptCommand, from, func(cardPath string) (string, error) {
		return fmt.Sprintf(countYourself, s.WordLimitCommand+" "+cardPath), nil
	})
}

// mapPrompt is the first pass's prompt with words' text of the card's length.
func mapPrompt(root string, s Settings, card, acceptCommand string, from *Dropped, words func(cardPath string) (string, error)) (string, error) {
	text, err := readPrompt(root, s.MapPrompt)
	if err != nil {
		return "", err
	}
	cardPath := s.CardPath(card)
	length, err := words(cardPath)
	if err != nil {
		return "", err
	}
	primer := ""
	if from != nil {
		primer = from.Primer()
	}
	return text + wordRule + length + "\n\n" + fmt.Sprintf(acceptRule, acceptCommand) + primer + cardsHeading + "\n" + cardPath + "\n", nil
}

// principlesNote tells the second pass where the principles are when the settings name a file for them.
const principlesNote = "## Principles\n\nRead the principles from the file `%s`: where this prompt says the principles card, read that file.\n\n"

// InvariantPrompt is the second pass's prompt: the package's prompt with the card's name and its present text after its
// last heading, then the list's lines as the check numbers them. A bullet that only introduces nested ones counts as a
// line there; a model counting by its own reading skipped it, and every number after it was off by one, so the check
// refused the whole list.
func InvariantPrompt(root string, s Settings, card string) (string, error) {
	text, err := readPrompt(root, s.InvariantPrompt)
	if err != nil {
		return "", err
	}
	body, ok := readFile(root, s.CardPath(card))
	if !ok {
		return "", fmt.Errorf("%s is not a file of the clone", s.CardPath(card))
	}
	principles := ""
	if s.PrinciplesFile != "" {
		if _, err := principlesText(root, s); err != nil {
			return "", err
		}
		principles = fmt.Sprintf(principlesNote, s.PrinciplesFile)
	}
	return text + principles + cardsHeading + "\n" + s.CardPath(card) + "\n\n" + body + numberedLines(body), nil
}

// numberedLines is the card's invariant lines, each with its number and first words, or nothing for a card with none.
func numberedLines(body string) string {
	lines := cardtext.Invariants(body)
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n## Numbered lines\n\nThe check numbers the lines of the invariant list as below, a line that only introduces nested ones included. Decide each number.\n\n")
	for i, line := range lines {
		words := strings.Fields(line)
		if len(words) > 8 {
			words = append(words[:8], "...")
		}
		fmt.Fprintf(&b, "%d. %s\n", i+1, strings.Join(words, " "))
	}
	return b.String()
}

// readPrompt is a prompt file's text, which ends with the heading the card goes under; the heading and what follows it
// are the caller's.
func readPrompt(root, file string) (string, error) {
	full := file
	if !filepath.IsAbs(full) {
		full = filepath.Join(root, file)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", fmt.Errorf("the prompt file: %w", err)
	}
	text, ok := strings.CutSuffix(strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), cardsHeading)
	if !ok {
		return "", fmt.Errorf("%s does not end with the %q heading the card goes under", file, cardsHeading)
	}
	return text, nil
}
