package linear

import (
	"fmt"
	"slices"
	"strings"
)

const (
	moveTeamQuery = `query($key: String!) { teams(first: 1, filter: {key: {eq: $key}}) { nodes {
  id key states { nodes { id name type position } } labels(first: 100) { nodes { id name } } } } }`
	moveReadQuery = `query($id: String!) { issue(id: $id) {
  id identifier team { id key } state { name type } labels { nodes { id name team { id } } }
  children(first: 100) { nodes { id } } } }`
	moveNowQuery = `query($id: String!) { issue(id: $id) {
  identifier team { key } state { name } labels { nodes { name } } } }`
	moveUpdateQuery = `mutation($id: String!, $input: IssueUpdateInput!) {
  issueUpdate(id: $id, input: $input) { success issue { identifier team { key } state { name } } } }`
)

// moveStep is one issue's move: what is sent, and what the owner is told about it.
type moveStep struct {
	id, from string
	input    map[string]any
	dropped  []string
	status   string   // the status it ends in
	kept     bool     // the status keeps its name
	byLinear bool     // Linear moved it with its parent and chose its labels and status
	was      string   // its status before
	had      []string // its labels before
}

// planMove maps an issue's labels and status onto the target team. A label with no team belongs to the workspace and
// stays; a team label stays when the target team has one of the same name, in any case; any other is dropped. The status
// keeps its name where the target team has it, else becomes the target's first status of the same type in workflow
// order. Linear refuses a team change that keeps the old team's labels or status, so both are always sent.
func planMove(issue, target *Object) (*moveStep, error) {
	targetLabels := nodes(target.Get("labels"))
	labelIds := []any{}
	var dropped, had []string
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
		to = nil
		for _, s := range states {
			s := asObject(s)
			if s.Get("type") == state.Get("type") && (to == nil || position(s) < position(to)) {
				to = s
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

// position is a status's place in its team's workflow.
func position(state *Object) float64 {
	n, _ := state.Get("position").(Number)
	if n == "" {
		return 0
	}
	return n.Float()
}

// asLinearMoved is the step as Linear did it when it moved a sub-issue with its parent: the labels and status it
// chose, compared with those the sub-issue had.
func (s *moveStep) asLinearMoved(now *Object) *moveStep {
	done := &moveStep{from: s.from, was: s.was, byLinear: true, status: text(asObject(now.Get("state")).Get("name"))}
	done.kept = done.status == s.was
	have := names(now.Get("labels"))
	for _, l := range s.had {
		if !slices.ContainsFunc(have, func(h string) bool { return strings.EqualFold(h, l) }) {
			done.dropped = append(done.dropped, l)
		}
	}
	return done
}

// lines are what the owner is told about one moved issue, now known as key.
func (s *moveStep) lines(key, team string) []string {
	out := []string{fmt.Sprintf("%s is now %s", s.from, key)}
	switch {
	case len(s.dropped) > 0 && s.byLinear:
		out = append(out, fmt.Sprintf("  labels dropped by Linear: %s", join(s.dropped, ", ")))
	case len(s.dropped) > 0:
		out = append(out, fmt.Sprintf("  labels dropped (not in %s): %s", team, join(s.dropped, ", ")))
	}
	switch {
	case s.kept:
	case s.byLinear:
		out = append(out, fmt.Sprintf("  status '%s' set by Linear to '%s'", s.was, s.status))
	default:
		out = append(out, fmt.Sprintf("  status '%s' is not in %s: now '%s'", s.was, team, s.status))
	}
	return out
}

func (c *Client) moveOne(s *moveStep) (*Object, error) {
	data, err := c.Query(moveUpdateQuery, map[string]any{"id": s.id, "input": s.input})
	if err != nil {
		return nil, err
	}
	reply := asObject(data.Get("issueUpdate"))
	node := asObject(reply.Get("issue"))
	if node == nil || reply.Get("success") != true {
		return nil, failf("Linear did not move %s", s.from)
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
	e.Set("byLinear", s.byLinear)
	return e
}

// readTree reads an issue and, depth first, every sub-issue under it that is in its parent's team; a sub-issue in
// another team is named in others and not read further.
func (c *Client) readTree(id, team string, others *[]string) ([]*Object, error) {
	data, err := c.Query(moveReadQuery, map[string]any{"id": id})
	if err != nil {
		return nil, err
	}
	node := asObject(data.Get("issue"))
	if node == nil {
		return nil, fmt.Errorf("unknown issue: %s", id)
	}
	own := text(asObject(node.Get("team")).Get("key"))
	if team != "" && own != team {
		*others = append(*others, text(node.Get("identifier")))
		return nil, nil
	}
	tree := []*Object{node}
	for _, ch := range nodes(node.Get("children")) {
		below, err := c.readTree(text(asObject(ch).Get("id")), own, others)
		if err != nil {
			return nil, err
		}
		tree = append(tree, below...)
	}
	return tree, nil
}

// Move moves an issue and its sub-issues, at any depth, to another team. Every label and status is mapped before
// anything is written, so a status with no match changes nothing. After the issue's own write, each sub-issue is read
// again and moved only if Linear left it in the old team. Sub-issues in a third team stay where they are and are named.
// Once something has moved, an error names what moved.
func (c *Client) Move(issue, teamKey string) (*Result, error) {
	var others []string
	tree, err := c.readTree(issue, "", &others)
	if err != nil {
		return nil, err
	}
	root := tree[0]
	if strings.EqualFold(text(asObject(root.Get("team")).Get("key")), teamKey) {
		return nil, fmt.Errorf("%s is already in team %s", text(root.Get("identifier")), teamKey)
	}
	data, err := c.Query(moveTeamQuery, map[string]any{"key": teamKey})
	if err != nil {
		return nil, err
	}
	found := nodes(data.Get("teams"))
	if len(found) == 0 {
		return nil, fmt.Errorf("unknown team key: %s", teamKey)
	}
	target := asObject(found[0])
	team := text(target.Get("key"))
	var steps []*moveStep
	for _, n := range tree {
		s, err := planMove(n, target)
		if err != nil {
			return nil, err
		}
		steps = append(steps, s)
	}
	var lines, done []string
	entries := []any{}
	failed := func(err error) error { return fmt.Errorf("%w; already moved: %s", err, join(done, ", ")) }
	for i, s := range steps {
		var now *Object
		if i > 0 {
			read, err := c.Query(moveNowQuery, map[string]any{"id": s.id})
			if err != nil {
				return nil, failed(err)
			}
			if now = asObject(read.Get("issue")); now == nil {
				return nil, failed(fmt.Errorf("%s could not be read again", s.from))
			}
			if strings.EqualFold(text(asObject(now.Get("team")).Get("key")), team) {
				s = s.asLinearMoved(now)
			} else {
				now = nil
			}
		}
		if now == nil {
			if now, err = c.moveOne(s); err != nil {
				if i == 0 {
					return nil, err
				}
				return nil, failed(err)
			}
		}
		key := text(now.Get("identifier"))
		done = append(done, s.from+" -> "+key)
		entries = append(entries, movedEntry(s, now))
		lines = append(lines, s.lines(key, team)...)
	}
	left := []any{}
	for _, o := range others {
		left = append(left, o)
	}
	if len(others) > 0 {
		lines = append(lines, "Left in their own teams: "+join(others, ", "))
	}
	result := asObject(entries[0])
	result.Set("team", team)
	result.Set("subIssues", entries[1:])
	result.Set("leftInOtherTeams", left)
	return &Result{result, join(lines, "\n")}, nil
}
