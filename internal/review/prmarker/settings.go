package prmarker

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// FillMarks is text (a review settings file) with each mark of marks (`@NAME@`) replaced by its value: a project may keep a
// bot's login out of the file it commits and have the daemon fill it, as the tool that reads the file cannot.
func FillMarks(text string, marks map[string]string) string {
	for name, value := range marks {
		text = strings.ReplaceAll(text, "@"+name+"@", value)
	}
	return text
}

// ReadAnswering is the exchange a repository's own review settings (its default branch's file, marks filled) describe: the
// marker, and the logins, of which the App's own login bot answers and the others make requests. An error says why the
// repository cannot be answered; it holds no text of the file. When the settings give a marker and no logins, the logins are
// the session bot and the landing bot of factory, the default branch's factory.toml ("" for none).
func ReadAnswering(text string, marks map[string]string, bot, factory string) (Answering, error) {
	var file struct {
		GitHub struct {
			Marker string   `toml:"marker"`
			Logins []string `toml:"logins"`
		} `toml:"github"`
	}
	_, err := toml.Decode(FillMarks(text, marks), &file)
	if err == nil && strings.TrimSpace(file.GitHub.Marker) != "" && len(file.GitHub.Logins) == 0 && factory != "" {
		if bots, berr := config.ReadBots(factory); berr == nil {
			file.GitHub.Logins = bots.Logins()
		}
	}
	if err != nil || strings.TrimSpace(file.GitHub.Marker) == "" || len(file.GitHub.Logins) == 0 {
		return Answering{}, fmt.Errorf("its review settings have no [github] marker and logins")
	}
	if !slices.Contains(file.GitHub.Logins, bot) {
		return Answering{}, fmt.Errorf("its review settings do not list the App's own login %s, so it answers nothing", bot)
	}
	a := Answering{Name: file.GitHub.Marker, Service: bot}
	for _, login := range file.GitHub.Logins {
		if login != bot {
			a.Sessions = append(a.Sessions, login)
		}
	}
	return a, nil
}

// StartedNotes is how many started notes of the service are on the pull request for head.
func (a Answering) StartedNotes(comments []githubapp.Comment, head string) int {
	n := 0
	for _, c := range comments {
		if h, _, ok := a.note(c, "started"); ok && h == head {
			n++
		}
	}
	return n
}
