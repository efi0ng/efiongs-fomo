package pmcheck

import (
	"context"
	"fmt"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// needsOwnerLabel is the Factory's own workflow label for what waits on the owner.
const needsOwnerLabel = "needs owner"

// group is one team and label of the products: every product that names both shares one set of lists.
type group struct {
	team, label string
}

func (g group) heading(list string) string {
	if g.label == "" {
		return g.team + " " + list
	}
	return g.team + "/" + g.label + " " + list
}

// listing is one of a group's lists, asked of Linear one after the other.
type listing struct {
	name string
	opts linear.ListOptions
	// owner is the needs owner list, whose lines carry the status, or only the key when an earlier list printed it.
	owner bool
}

func (g group) listings() []listing {
	labels := func(extra ...string) []string {
		if g.label == "" {
			return extra
		}
		return append(extra, g.label)
	}
	base := linear.ListOptions{Team: g.team, OpenOnly: true, AllPages: true}
	with := func(status string, top bool, extra ...string) linear.ListOptions {
		o := base
		o.Status, o.TopLevel, o.Labels = status, top, labels(extra...)
		return o
	}
	return []listing{
		{name: "In Progress", opts: with("In Progress", false)},
		{name: "In Review", opts: with("In Review", false)},
		{name: "Refined", opts: with("Refined", true)},
		{name: needsOwnerLabel, opts: with("", false, needsOwnerLabel), owner: true},
	}
}

// linearEnv reads the login as everywhere in the client: the environment first, else the files login_from's .env
// names. It is login_from's folder, never the current one, so the login does not change with where the PM stands.
func (c *checker) linearEnv() *linear.Env {
	return linear.NewEnv(c.Env, c.Home, c.set.LoginFrom)
}

// issues is the Linear lists of each team and label the products name, read with one client, one list after the
// other, so one token serves all. When one reason fails every list it is said once.
func (c *checker) issues(ctx context.Context) []Part {
	var groups []group
	var parts []Part
	seen := map[group]bool{}
	for _, p := range c.readable() {
		if p.Team == "" {
			parts = append(parts, fail(p.Name()+" Linear", p.File+": linear_team is missing"))
			continue
		}
		g := group{p.Team, p.Label}
		if !seen[g] {
			seen[g] = true
			groups = append(groups, g)
		}
	}
	if len(groups) == 0 {
		return parts
	}
	env := c.linearEnv()
	client, err := linear.ClientFromEnv(env)
	if err != nil {
		return append(parts, fail("Linear", "linear: "+lastLine(err.Error())))
	}
	ctx, cancel := context.WithTimeout(ctx, linearLimit)
	defer cancel()
	client = client.WithContext(ctx)
	var listed []Part
	var reasons []string
	for _, g := range groups {
		printed := map[string]bool{}
		for _, l := range g.listings() {
			part := Part{Heading: g.heading(l.name)}
			issues, err := client.List(l.opts, env)
			if err != nil {
				reason := "linear: " + lastLine(err.Error())
				reasons = append(reasons, reason)
				listed = append(listed, fail(part.Heading, reason))
				continue
			}
			for _, issue := range issues {
				part.Lines = append(part.Lines, issueLine(issue, l.owner, printed))
			}
			listed = append(listed, part)
		}
	}
	if len(reasons) == len(listed) && allSame(reasons) {
		return append(parts, fail("Linear", reasons[0]))
	}
	return append(parts, listed...)
}

func allSame(reasons []string) bool {
	for _, r := range reasons {
		if r != reasons[0] {
			return false
		}
	}
	return len(reasons) > 0
}

// issueLine is `<key> <title>`; in needs owner `<key> [<status>] <title>`, or the key alone when an earlier list
// of the group printed the issue.
func issueLine(issue any, owner bool, printed map[string]bool) string {
	obj, _ := issue.(*linear.Object)
	key, _ := obj.Get("identifier").(string)
	title, _ := obj.Get("title").(string)
	state, _ := obj.Get("state").(*linear.Object)
	status, _ := state.Get("name").(string)
	switch {
	case owner && printed[key]:
		return key
	case owner:
		return fmt.Sprintf("%s [%s] %s", key, status, title)
	}
	printed[key] = true
	return key + " " + title
}
