package browsertest

// What the tests read of a model: only the parts they hold the page to. Go's JSON field names match these case-blind.

type question struct{ Question, Detail, Confirm, Keep string }

type action struct {
	ID, Label, Hint string
	Ask, Then       *question
	AskNow          bool
}

type memory struct {
	Words, Hover string
	Graph        map[string]string
}

type part struct {
	Kind    string
	Striped bool
	Percent float64
}

type modelSpend struct {
	Label, Figure, Hover string
	Near                 bool
	Parts                []part
	Key                  []struct{ Kind, Label, Figure string }
}

type podRow struct {
	Key, Name string
	Detail    []string
	Drop      *action
}

type view struct {
	Header   struct{ Rest, RestHover string }
	Balance  string
	Tabs     []struct{ ID, Name string }
	Warnings []struct {
		Title   string
		Actions []action
	}
	Now struct {
		Today   struct{ Model modelSpend }
		Merging struct {
			Rows []struct {
				Name   string
				Memory *memory
			}
		}
		Pods struct{ Rows []podRow }
	}
	Merges struct {
		Runner struct {
			Rows []struct {
				Name, Sub, Figure string
				Action            *action
			}
			Actions []action
			Note    string
		}
		Factory struct{ Actions []action }
	}
	History struct{ Choices []struct{ ID, Label string } }
}
