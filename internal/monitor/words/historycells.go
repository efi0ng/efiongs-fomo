package words

import (
	"fmt"
	"math"
)

// The History table's cells: a figure that is not known reads "?" and one known only in part starts with ">"; never $0.

// HistoryCell is one cell of a row: its words, what hovering over it says and, for a model provider, its colour.
type HistoryCell struct {
	Text  string `json:"text"`
	Hover string `json:"hover,omitempty"`
	Tone  string `json:"tone,omitempty"` // a model provider's colour: anthropic, openai or other
}

// HistoryRow is one line of the table: the heading (the name, then the note after it) and eight cells.
type HistoryRow struct {
	Name      string      `json:"name"`
	Note      string      `json:"note"`  // after the name: the kind of pod, or why the run did not land, or why a sweep was refused
	Hover     string      `json:"hover"` // the whole heading, for a name too long for the line
	URL       string      `json:"url"`
	Tone      string      `json:"tone"` // red for a run that did not land or a sweep that failed
	When      HistoryCell `json:"when"`
	Time      HistoryCell `json:"time"`
	Pod       HistoryCell `json:"pod"`
	PodCost   HistoryCell `json:"podCost"`
	Harness   HistoryCell `json:"harness"`
	Model     HistoryCell `json:"model"`
	ModelCost HistoryCell `json:"modelCost"`
	Sub       HistoryCell `json:"sub"`
}

// headed gives the row its heading words.
func headed(row HistoryRow) HistoryRow {
	row.Hover = row.Name
	if row.Note != "" {
		row.Hover += " · " + row.Note
	}
	return row
}

const notKnown = "Not known"

func unknownCell(why string) HistoryCell {
	if why == "" {
		why = notKnown
	}
	return HistoryCell{Text: "?", Hover: why}
}

// figureOf is a figure's cell: "?" when unknown (also a partial figure of nothing), ">" before it when known in part.
func figureOf(text string, known, partial bool, why string) HistoryCell {
	switch {
	case !known:
		return unknownCell(why)
	case partial:
		return HistoryCell{Text: ">" + text, Hover: "At least: " + partialWhy(why)}
	}
	return HistoryCell{Text: text}
}

func partialWhy(why string) string {
	if why == "" {
		return "the rest was not seen"
	}
	return why
}

// tableMoney is dollars as the table says them: cents, thousandths under a cent.
func tableMoney(amount float64) string {
	if amount > 0 && amount < 0.01 {
		return fmt.Sprintf("$%.3f", amount)
	}
	return fmt.Sprintf("$%.2f", amount)
}

func moneyCell(amount *float64, partial bool, why string) HistoryCell {
	if amount == nil {
		return unknownCell(why)
	}
	return figureOf(tableMoney(*amount), true, partial, why)
}

// timeCell is a running time as HH:MM with the seconds rounded up.
func timeCell(seconds *float64, partial bool, why string) HistoryCell {
	if seconds == nil {
		return unknownCell(why)
	}
	minutes := int(math.Ceil(*seconds / 60))
	return figureOf(fmt.Sprintf("%02d:%02d", minutes/60, minutes%60), true, partial, why)
}

var providerWords = map[string][2]string{"runpod": {"RUN", "RunPod"}, "vastai": {"VST", "Vast.ai"}}
var harnessWords = map[string][2]string{"claude": {"CLD", "Claude Code"}, "pi": {"PI", "PI"}, "opencode": {"OPC", "OpenCode"}}
var modelWords = map[string][2]string{"anthropic": {"ANT", "Anthropic"}, "openai": {"OAI", "OpenAI"}, "other": {"OTH", "Other"}}

// codeCell is the code of a name in its table, "?" when the name is empty or not in it.
func codeCell(table map[string][2]string, id string) HistoryCell {
	w, ok := table[id]
	if !ok {
		return unknownCell("")
	}
	return HistoryCell{Text: w[0], Hover: w[1]}
}

func modelProviderCell(id string) HistoryCell {
	cell := codeCell(modelWords, id)
	if _, ok := modelWords[id]; ok {
		cell.Tone = id
	}
	return cell
}

// blank is a cell with nothing to say: the run has no such figure (a merge has no model).
var blank = HistoryCell{}
