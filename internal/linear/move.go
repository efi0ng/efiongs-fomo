package linear

import (
	"fmt"
	"slices"
	"strings"
)

const (
	moveIssueFields = `id identifier team { id key } state { name type } labels { nodes { id name team { id } } }`
	moveReadQuery   = `query($id: String!) { issue(id: $id) { ` + moveIssueFields + `
  children(first: 100) { nodes { ` + moveIssueFields + ` } } } }`
	moveChildrenQuery = `query($id: String!) { issue(id: $id) { children(first: 100) { nodes {
  id identifier team { key } state { name } labels { nodes { name } } } } } }`
	moveUpdateQuery = `mutation($id: String!, $input: IssueUpdateInput!) {
  issueUpdate(id: $id, input: $input) { success issue { identifier team { key } state { name } } } }`
)

// moveStep is one issue's move: what is sent, and what the owner is told about it.
type moveStep struct {
	id, from string
	input    map[string]any
	dropped  []string
	status   string   // the status it ends in
	kept     bool     // the status has the same name in the new team
	was      string   // its status before
	had      []string // its labels before
}

// planMove maps an issue's labels and status onto the target team. A label with no team belongs to the workspace and
// stays; a team label stays when the target team has one of the same name, in any case; any other is dropped. The status
// keeps its name where the target team has it, else becomes the target's first status of the same type. Linear refuses
// a team change that keeps the old team's labels or status, so both are always sent.
func planMove(issue, target *Object) (*moveStep, error) {
	targetLabels := nodes(target.Get("labels"))
	labelIds := []any{}
	var dropped []string
	var had []string
	for _, l := range nodes(issue.Get("labels")) {
		l := asObject(l)
		had = append(had, text(l.Get("name")))
		if !truthy(asObject(l.Get("team"))) {
			labelIds = append(labelIds, l.Get("id"))
			continue
		}
		if same, err := resolveItem(targetLabels, text(l.Get("name")), "label"); err == nil {
			labelIds = append(labelIds, same.Get("id"))
			continue
		}
		dropped = append(dropped, text(l.Get("name")))
	}
	state := asObject(issue.Get("state"))
	step := &moveStep{id: text(issue.Get("id")), from: text(issue.Get("identifier")), dropped: dropped, had: had,
		was: text(state.Get("name"))}
	states := nodes(target.Get("states"))
	to, err := resolveItem(states, step.was, "status")
	step.kept = err == nil
	if !step.kept {
		for _, s := range states {
			if asObject(s).Get("type") == state.Get("type") {
				to = asObject(s)
				break
			}
		}
		if to == nil {
			return nil, fmt.Errorf("%s: team %s has no status named '%s' nor any of its type (%s); nothing was moved",
				step.from, text(target.Get("key")), step.was, text(state.Get("type")))
		}
	}
	step.status = text(to.Get("name"))
	step.input = map[string]any{"teamId": target.Get("id"), "stateId": to.Get("id"), "labelIds": labelIds}
	return step, nil
}

// lines are what the owner is told about one moved issue, now known as key.
func (s *moveStep) lines(key, team string) []string {
	out := []string{fmt.Sprintf("%s is now %s", s.from, key)}
	if len(s.dropped) > 0 {
		out = append(out, fmt.Sprintf("  labels dropped (not in %s): %s", team, join(s.dropped, ", ")))
	}
	if !s.kept {
		out = append(out, fmt.Sprintf("  status '%s' is not in %s: now '%s'", s.was, team, s.status))
	}
	return out
}

// asLinearMoved is the step as Linear did it when it moved a sub-issue with its parent: the labels and status it
// chose, compared with those the sub-issue had.
func (s *moveStep) asLinearMoved(now *Object) *moveStep {
	done := &moveStep{from: s.from, was: s.was, status: text(asObject(now.Get("state")).Get("name"))}
	done.kept = done.status == s.was
	have := names(now.Get("labels"))
	for _, l := range s.had {
		if !slices.ContainsFunc(have, func(h string) bool { return strings.EqualFold(h, l) }) {
			done.dropped = append(done.dropped, l)
		}
	}
	return done
}

func (c *Client) moveOne(s *moveStep) (*Object, error) {
	data, err := c.Query(moveUpdateQuery, map[string]any{"id": s.id, "input": s.input})
	if err != nil {
		return nil, err
	}
	node := dig(data, "issueUpdate", "issue")
	if node == nil {
		return nil, failf("Linear's reply was not understood")
	}
	return node, nil
}

func movedEntry(s *moveStep, node *Object) *Object {
	e := NewObject()
	e.Set("from", s.from)
	e.Set("identifier", node.Get("identifier"))
	e.Set("status", s.status)
	e.Set("statusKept", s.kept)
	dropped := []any{}
	for _, d := range s.dropped {
		dropped = append(dropped, d)
	}
	e.Set("droppedLabels", dropped)
	return e
}

// Move moves an issue and its sub-issues to another team. Every label and status is mapped before anything is
// written, so a status with no match changes nothing. Sub-issues that Linear did not move with the issue are moved
// after it, each mapped the same way.
func (c *Client) Move(issue, teamKey string) (*Result, error) {
	data, err := c.Query(moveReadQuery, map[string]any{"id": issue})
	if err != nil {
		return nil, err
	}
	node := asObject(data.Get("issue"))
	if node == nil {
		return nil, fmt.Errorf("unknown issue: %s", issue)
	}
	if strings.EqualFold(text(asObject(node.Get("team")).Get("key")), teamKey) {
		return nil, fmt.Errorf("%s is already in team %s", text(node.Get("identifier")), teamKey)
	}
	target, err := c.Team(teamKey)
	if err != nil {
		return nil, err
	}
	team := text(target.Get("key"))
	parent, err := planMove(node, target)
	if err != nil {
		return nil, err
	}
	children := map[string]*moveStep{}
	for _, ch := range nodes(node.Get("children")) {
		s, err := planMove(asObject(ch), target)
		if err != nil {
			return nil, err
		}
		children[s.id] = s
	}
	moved, err := c.moveOne(parent)
	if err != nil {
		return nil, err
	}
	result := movedEntry(parent, moved)
	result.Set("team", team)
	lines := parent.lines(text(moved.Get("identifier")), team)
	subs := []any{}
	if len(children) > 0 {
		after, err := c.Query(moveChildrenQuery, map[string]any{"id": parent.id})
		if err != nil {
			return nil, err
		}
		for _, ch := range nodes(asObject(after.Get("issue")).Get("children")) {
			ch := asObject(ch)
			s := children[text(ch.Get("id"))]
			if s == nil {
				continue
			}
			now := ch
			if !strings.EqualFold(text(asObject(ch.Get("team")).Get("key")), team) {
				if now, err = c.moveOne(s); err != nil {
					return nil, fmt.Errorf("%s moved, but sub-issue %s did not: %w", text(moved.Get("identifier")), s.from, err)
				}
			} else {
				s = s.asLinearMoved(now)
			}
			subs = append(subs, movedEntry(s, now))
			lines = append(lines, s.lines(text(now.Get("identifier")), team)...)
		}
	}
	result.Set("subIssues", subs)
	return &Result{result, join(lines, "\n")}, nil
}
