package words

import "fmt"

// Ask is the question a button puts in the window before it runs.
type Ask struct {
	Question string `json:"question"`
	Detail   string `json:"detail"`
	Confirm  string `json:"confirm"`
	Keep     string `json:"keep"`
}

// Action is a button on offer, as the page gets it.
type Action struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Tone    string `json:"tone"`
	Hint    string `json:"hint"`
	Tooltip string `json:"tooltip"`
	Busy    string `json:"busy"` // what it says from the press until the command ends
	Ask     *Ask   `json:"ask"`
	Then    *Ask   `json:"then"`   // asked after the first question's yes: only its yes runs the command
	AskNow  bool   `json:"askNow"` // the page opens Ask by itself when this button appears (a drop that ended refused)
}

func countWords(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
