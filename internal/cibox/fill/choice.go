package fill

import (
	"fmt"
	"slices"
	"strings"
)

// choices are the arguments of one flag that picks things among those a command names: --take, --replace or --plain.
// Each is `all`, a label as it is printed, or a bare name that stands for one thing only.
type choices struct {
	flag string
	args []string
	used []bool
	bare map[int][]string // by argument: what it named by a bare name
}

func newChoices(flag string, args []string) *choices {
	return &choices{flag: flag, args: args, used: make([]bool, len(args)), bare: map[int][]string{}}
}

// named says whether the thing is picked. bare is its name without a file, "" when it has none; labels are the spellings
// a command prints, the first the one to show.
func (c *choices) named(bare string, labels ...string) bool {
	picked := false
	for i, arg := range c.args {
		switch {
		case arg == "all" || slices.Contains(labels, arg):
		case bare != "" && arg == bare:
			c.bare[i] = append(c.bare[i], labels[0])
		default:
			continue
		}
		c.used[i], picked = true, true
	}
	return picked
}

// check refuses an argument that named nothing or, by a bare name, things of several files. No argument is repeated:
// one may be a value given by mistake.
func (c *choices) check() error {
	for i, arg := range c.args {
		switch {
		case arg == "all":
		case !c.used[i]:
			return fmt.Errorf("%s number %d names nothing there is to choose (give a name, or the file and name as printed): nothing was written", c.flag, i+1)
		case len(c.bare[i]) > 1:
			return fmt.Errorf("%s by that name alone would act in more than one file (%s): give the file and name as printed; nothing was written", c.flag, strings.Join(c.bare[i], ", "))
		}
	}
	return nil
}
