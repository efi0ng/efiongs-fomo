package linear

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

const teamQuery = `query($key: String!) { teams(first: 1, filter: {key: {eq: $key}}) { nodes {
  id key name states { nodes { id name type } } labels(first: 100) { nodes { id name } } } } }`

// A label with no team belongs to the workspace; a team's issues can use it.
const workspaceLabelsQuery = `query { issueLabels(first: 250, filter: {team: {null: true}}) { nodes { name } } }`

const issueQuery = `query($id: String!) { issue(id: $id) { id identifier title description url priority priorityLabel state { name } team { key }
  labels { nodes { name } } parent { identifier } delegate { name } project { name } projectMilestone { name }
  relations { nodes { type relatedIssue { identifier } } }
  inverseRelations { nodes { type issue { identifier } } }
  attachments { nodes { title url } }
  children { nodes { identifier title priority prioritySortOrder state { name type } } }
  comments { nodes { body createdAt user { name } } } } }`

const (
	viewerQuery     = `query { viewer { id name } }`
	usersQuery      = `query { users(first: 100) { nodes { id name displayName email active } } }`
	projectsQuery   = `query { projects(first: 100) { nodes { id name } } }`
	milestonesQuery = `query($id: String!) { project(id: $id) {
  projectMilestones(first: 50) { nodes { id name sortOrder progress } } } }`
)

var (
	setupStatuses = []string{"Backlog", "Todo", "Refined", "In Progress", "In Review", "Done", "Canceled"}
	setupLabels   = []string{"refining", "needs owner", "escaped"}
)

// Team is a team's id, key, name, statuses and labels.
func (c *Client) Team(key string) (*Object, error) {
	data, err := c.Query(teamQuery, map[string]any{"key": key})
	if err != nil {
		return nil, err
	}
	found := nodes(data.Get("teams"))
	if len(found) == 0 {
		return nil, fmt.Errorf("unknown team key: %s", key)
	}
	return asObject(found[0]), nil
}

// FormatTeam is a team's text form.
func FormatTeam(team *Object) string {
	var states []string
	for _, s := range nodes(team.Get("states")) {
		s := asObject(s)
		states = append(states, fmt.Sprintf("  %s (%s)", text(s.Get("name")), text(s.Get("type"))))
	}
	labels := "  (none)"
	if l := names(team.Get("labels")); len(l) > 0 {
		labels = "  " + join(l, "\n  ")
	}
	return fmt.Sprintf("Team %s: %s\nStatuses:\n%s\nLabels:\n%s", text(team.Get("key")), text(team.Get("name")),
		join(states, "\n"), labels)
}

// CheckSetup is read only: the team query shows the login works. A label counts when the team or the workspace
// has it. The result names statuses and labels, never a secret.
func (c *Client) CheckSetup(teamKey, label string) (*Object, error) {
	team, err := c.Team(teamKey)
	if err != nil {
		return nil, err
	}
	data, err := c.Query(workspaceLabelsQuery, nil)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, n := range names(team.Get("states")) {
		have["status "+strings.ToLower(n)] = true
	}
	for _, n := range append(names(team.Get("labels")), names(data.Get("issueLabels"))...) {
		have["label "+strings.ToLower(n)] = true
	}
	labels := append([]string{}, setupLabels...)
	if label != "" {
		labels = append(labels, label)
	}
	var missing []string
	for _, n := range setupStatuses {
		if !have["status "+strings.ToLower(n)] {
			missing = append(missing, "status "+n)
		}
	}
	for _, n := range labels {
		if !have["label "+strings.ToLower(n)] {
			missing = append(missing, "label "+n)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("team %s is missing: %s", teamKey, join(missing, ", "))
	}
	result := NewObject()
	result.Set("team", teamKey)
	result.Set("login", "works")
	result.Set("statuses", stringList(setupStatuses))
	result.Set("labels", stringList(labels))
	return result, nil
}

func stringList(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

// FormatCheckSetup is the check's text form.
func FormatCheckSetup(r *Object) string {
	return fmt.Sprintf("Team %s: login works; statuses present: %s; labels present: %s", text(r.Get("team")),
		join(plain(r.Get("statuses")), ", "), join(plain(r.Get("labels")), ", "))
}

func plain(v any) []string {
	var out []string
	for _, e := range asList(v) {
		out = append(out, text(e))
	}
	return out
}

// Show is one issue with its project, relations, attachments, sub-issues (in the app's order) and comments.
func (c *Client) Show(id string) (*Object, error) {
	data, err := c.Query(issueQuery, map[string]any{"id": id})
	if err != nil {
		return nil, err
	}
	issue := asObject(data.Get("issue"))
	if issue == nil {
		return nil, fmt.Errorf("unknown issue: %s", id)
	}
	children := asObject(issue.Get("children"))
	children.Set("nodes", inAppOrder(nodes(children)))
	return issue, nil
}

// inAppOrder lists sub-issues as the Linear app does when ordered by priority: Urgent (1) to Low (4), then No
// priority (0), and by prioritySortOrder (what dragging sets) within a priority. The API returns them newest first.
func inAppOrder(children []any) []any {
	out := append([]any{}, children...)
	rank := func(c any) float64 {
		if p := asObject(c).Get("priority"); truthy(p) {
			return p.(Number).Float()
		}
		return 5
	}
	order := func(c any) float64 {
		n, _ := asObject(c).Get("prioritySortOrder").(Number)
		return n.Float()
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ri, rj := rank(out[i]), rank(out[j]); ri != rj {
			return ri < rj
		}
		return order(out[i]) < order(out[j])
	})
	return out
}

func issueLine(n *Object) string {
	line := fmt.Sprintf("%s  [%s]  %s", text(n.Get("identifier")), text(asObject(n.Get("state")).Get("name")), text(n.Get("title")))
	if l := names(n.Get("labels")); len(l) > 0 {
		line += "  (" + join(l, ", ") + ")"
	}
	return line
}

var (
	relationForward = map[string]string{"blocks": "blocks", "duplicate": "duplicate of", "related": "related to"}
	relationInverse = map[string]string{"blocks": "blocked by", "duplicate": "duplicated by", "related": "related to"}
)

func relationWord(words map[string]string, kind string) string {
	if w, ok := words[kind]; ok {
		return w
	}
	return kind
}

// FormatIssue is an issue's text form.
func FormatIssue(issue *Object) string {
	lines := []string{issueLine(issue), text(issue.Get("url")), "Priority: " + text(issue.Get("priorityLabel"))}
	if p := asObject(issue.Get("parent")); truthy(p) {
		lines = append(lines, "Parent: "+text(p.Get("identifier")))
	}
	if d := asObject(issue.Get("delegate")); truthy(d) {
		lines = append(lines, "Delegate: "+text(d.Get("name")))
	}
	if p := asObject(issue.Get("project")); truthy(p) {
		lines = append(lines, "Project: "+text(p.Get("name")))
	}
	if m := asObject(issue.Get("projectMilestone")); truthy(m) {
		lines = append(lines, "Milestone: "+text(m.Get("name")))
	}
	if truthy(issue.Get("description")) {
		lines = append(lines, "", text(issue.Get("description")))
	}
	if children := nodes(issue.Get("children")); len(children) > 0 {
		lines = append(lines, "", "Sub-issues:")
		for _, c := range children {
			c := asObject(c)
			lines = append(lines, fmt.Sprintf("  %s  [%s]  %s", text(c.Get("identifier")),
				text(asObject(c.Get("state")).Get("name")), text(c.Get("title"))))
		}
	}
	var relations []string
	for _, r := range nodes(issue.Get("relations")) {
		r := asObject(r)
		relations = append(relations, relationWord(relationForward, text(r.Get("type")))+" "+text(asObject(r.Get("relatedIssue")).Get("identifier")))
	}
	for _, r := range nodes(issue.Get("inverseRelations")) {
		r := asObject(r)
		relations = append(relations, relationWord(relationInverse, text(r.Get("type")))+" "+text(asObject(r.Get("issue")).Get("identifier")))
	}
	if len(relations) > 0 {
		lines = append(lines, "", "Relations:")
		for _, r := range relations {
			lines = append(lines, "  "+r)
		}
	}
	if attachments := nodes(issue.Get("attachments")); len(attachments) > 0 {
		lines = append(lines, "", "Attachments:")
		for _, a := range attachments {
			a := asObject(a)
			lines = append(lines, fmt.Sprintf("  %s  %s", text(a.Get("title")), text(a.Get("url"))))
		}
	}
	if comments := nodes(issue.Get("comments")); len(comments) > 0 {
		lines = append(lines, "", "Comments:")
		for _, c := range comments {
			c := asObject(c)
			who := "unknown"
			if u := asObject(c.Get("user")); truthy(u) {
				who = text(u.Get("name")) // a user without a name reads "None", as the Python client prints it
			}
			lines = append(lines, fmt.Sprintf("  %s  %s: %s", text(c.Get("createdAt")), who, text(c.Get("body"))))
		}
	}
	return join(lines, "\n")
}

func resolveItem(items []any, name, kind string) (*Object, error) {
	for _, item := range items {
		if strings.EqualFold(text(asObject(item).Get("name")), name) {
			return asObject(item), nil
		}
	}
	var known []string
	for _, item := range items {
		known = append(known, text(asObject(item).Get("name")))
	}
	return nil, fmt.Errorf("unknown %s '%s' (known: %s)", kind, name, join(known, ", "))
}

func (c *Client) findProject(name string) (*Object, error) {
	data, err := c.Query(projectsQuery, nil)
	if err != nil {
		return nil, err
	}
	return resolveItem(nodes(data.Get("projects")), name, "project")
}

func (c *Client) projectMilestones(project *Object) ([]any, error) {
	data, err := c.Query(milestonesQuery, map[string]any{"id": project.Get("id")})
	if err != nil {
		return nil, err
	}
	return nodes(asObject(data.Get("project")).Get("projectMilestones")), nil
}

func (c *Client) findMilestone(project *Object, name string) (*Object, error) {
	all, err := c.projectMilestones(project)
	if err != nil {
		return nil, err
	}
	return resolveItem(all, name, "milestone")
}

// Milestones lists a project's milestones in their order.
func (c *Client) Milestones(projectName string) ([]any, error) {
	project, err := c.findProject(projectName)
	if err != nil {
		return nil, err
	}
	all, err := c.projectMilestones(project)
	if err != nil {
		return nil, err
	}
	out := append([]any{}, all...)
	sort.SliceStable(out, func(i, j int) bool { return sortOrder(out[i]) < sortOrder(out[j]) })
	return out, nil
}

func sortOrder(m any) float64 { n, _ := asObject(m).Get("sortOrder").(Number); return n.Float() }

// FormatMilestones is the milestones' text form: name and progress.
func FormatMilestones(milestones []any) string {
	var lines []string
	for _, m := range milestones {
		m := asObject(m)
		var progress float64
		if n, ok := m.Get("progress").(Number); ok {
			progress = n.Float()
		}
		lines = append(lines, fmt.Sprintf("%s  %d%%", text(m.Get("name")), int(math.RoundToEven(progress*100))))
	}
	if len(lines) == 0 {
		return "(no milestones)"
	}
	return join(lines, "\n")
}

// ResolveUser is the id of `me` (the login's own user), `owner` (the user LINEAR_OWNER names) or the one active
// user whose name, display name or email matches, exactly, else by a part of it.
func (c *Client) ResolveUser(who string, env *Env) (string, error) {
	switch strings.ToLower(who) {
	case "me":
		data, err := c.Query(viewerQuery, nil)
		if err != nil {
			return "", err
		}
		return text(asObject(data.Get("viewer")).Get("id")), nil
	case "owner":
		owner, err := env.FindSetting("LINEAR_OWNER")
		if err != nil {
			return "", err
		}
		if owner == "" {
			return "", errors.New("LINEAR_OWNER is not set " + missingSource)
		}
		who = owner
	}
	data, err := c.Query(usersQuery, nil)
	if err != nil {
		return "", err
	}
	var users []*Object
	for _, u := range nodes(data.Get("users")) {
		if u := asObject(u); !u.Has("active") || truthy(u.Get("active")) {
			users = append(users, u)
		}
	}
	needle := strings.ToLower(who)
	field := func(u *Object, f string) string { s, _ := u.Get(f).(string); return strings.ToLower(s) }
	for _, matches := range []func(*Object) bool{
		func(u *Object) bool {
			return field(u, "name") == needle || field(u, "displayName") == needle || field(u, "email") == needle
		},
		func(u *Object) bool {
			return strings.Contains(field(u, "name"), needle) || strings.Contains(field(u, "displayName"), needle) ||
				strings.Contains(field(u, "email"), needle)
		},
	} {
		var found []*Object
		for _, u := range users {
			if matches(u) {
				found = append(found, u)
			}
		}
		if len(found) == 1 {
			return text(found[0].Get("id")), nil
		}
		if len(found) > 1 {
			var described []string
			for _, u := range found {
				email := "?"
				if truthy(u.Get("email")) {
					email = text(u.Get("email"))
				}
				described = append(described, fmt.Sprintf("%s <%s>", text(u.Get("name")), email))
			}
			return "", fmt.Errorf("'%s' matches more than one user (%s)", who, join(described, ", "))
		}
	}
	return "", fmt.Errorf("unknown user '%s'", who)
}
