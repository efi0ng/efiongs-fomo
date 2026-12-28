package linear

import (
	"fmt"
	"slices"
	"strings"
)

const (
	issueTeamQuery = `query($id: String!) { issue(id: $id) { id team { key } } }`
	createQuery    = `mutation($input: IssueCreateInput!) { issueCreate(input: $input) {
  success issue { identifier title url } } }`
	updateQuery = `mutation($id: String!, $input: IssueUpdateInput!) {
  issueUpdate(id: $id, input: $input) { success issue { identifier title state { name } assignee { name } delegate { name } } } }`
	descriptionQuery = `query($id: String!) { issue(id: $id) { identifier description } }`
	commentQuery     = `mutation($input: CommentCreateInput!) { commentCreate(input: $input) {
  success comment { id } } }`
	addLabelQuery = `mutation($id: String!, $labelId: String!) {
  issueAddLabel(id: $id, labelId: $labelId) { success } }`
	removeLabelQuery = `mutation($id: String!, $labelId: String!) {
  issueRemoveLabel(id: $id, labelId: $labelId) { success } }`
	createLabelQuery = `mutation($input: IssueLabelCreateInput!) { issueLabelCreate(input: $input) {
  success issueLabel { id name } } }`
	parentQuery = `query($id: String!) { issue(id: $id) { project { id name } projectMilestone { id name } } }`
)

// Result is what a write command returns: Linear's answer for --json, and the line or lines to print.
type Result struct {
	Data any
	Text string
}

// priorities are Linear's priority numbers, in the order the error line lists them; 0 means none.
var priorities = []struct {
	name   string
	number int
}{{"none", 0}, {"urgent", 1}, {"high", 2}, {"medium", 3}, {"low", 4}}

func priorityNumber(level string) (int, error) {
	var known []string
	for _, p := range priorities {
		if p.name == strings.ToLower(level) {
			return p.number, nil
		}
		known = append(known, p.name)
	}
	return 0, fmt.Errorf("unknown priority '%s' (known: %s)", level, join(known, ", "))
}

// dig follows the keys of a mutation's answer; nil when one is missing.
func dig(data *Object, keys ...string) *Object {
	for _, k := range keys {
		data = asObject(data.Get(k))
	}
	return data
}

// update changes an issue and returns it as Linear answers.
func (c *Client) update(issue string, input map[string]any) (*Object, error) {
	data, err := c.Query(updateQuery, map[string]any{"id": issue, "input": input})
	if err != nil {
		return nil, err
	}
	node := dig(data, "issueUpdate", "issue")
	if node == nil {
		return nil, fmt.Errorf("unknown issue: %s", issue)
	}
	return node, nil
}

// teamOfIssue is the team the issue belongs to, with its statuses and labels.
func (c *Client) teamOfIssue(issue string) (*Object, error) {
	data, err := c.Query(issueTeamQuery, map[string]any{"id": issue})
	if err != nil {
		return nil, err
	}
	node := asObject(data.Get("issue"))
	if node == nil {
		return nil, fmt.Errorf("unknown issue: %s", issue)
	}
	return c.Team(text(asObject(node.Get("team")).Get("key")))
}

// CreateOptions describe a new issue. Description and DescriptionFile are nil when not given.
type CreateOptions struct {
	Team, Title                  string
	Description, DescriptionFile *string
	Parent                       string
	Labels                       []string
	Status, Assignee, Priority   string
	Project, Milestone           string
}

// Create makes an issue; a sub-issue follows its parent's project and milestone.
func (c *Client) Create(o CreateOptions, env *Env) (*Result, error) {
	description, err := textOrFile(o.Description, o.DescriptionFile, "--description", "--description-file")
	if err != nil {
		return nil, err
	}
	team, err := c.Team(o.Team)
	if err != nil {
		return nil, err
	}
	input := map[string]any{"teamId": team.Get("id"), "title": o.Title}
	if description != nil && *description != "" {
		input["description"] = *description
	}
	if o.Parent != "" {
		input["parentId"] = o.Parent
	}
	if len(o.Labels) > 0 {
		var ids []any
		for _, name := range o.Labels {
			l, err := resolveItem(nodes(team.Get("labels")), name, "label")
			if err != nil {
				return nil, err
			}
			ids = append(ids, l.Get("id"))
		}
		input["labelIds"] = ids
	}
	if o.Status != "" {
		s, err := resolveItem(nodes(team.Get("states")), o.Status, "status")
		if err != nil {
			return nil, err
		}
		input["stateId"] = s.Get("id")
	}
	if o.Assignee != "" {
		if input["assigneeId"], err = c.ResolveUser(o.Assignee, env); err != nil {
			return nil, err
		}
	}
	if o.Priority != "" {
		if input["priority"], err = priorityNumber(o.Priority); err != nil {
			return nil, err
		}
	}
	project, milestone, err := c.projectAndMilestone(o.Parent, o.Project, o.Milestone)
	if err != nil {
		return nil, err
	}
	if project != nil {
		input["projectId"] = project
	}
	if milestone != nil {
		input["projectMilestoneId"] = milestone
	}
	data, err := c.Query(createQuery, map[string]any{"input": input})
	if err != nil {
		return nil, err
	}
	issue := dig(data, "issueCreate", "issue")
	if issue == nil {
		return nil, failf("Linear's reply was not understood")
	}
	return &Result{issue, fmt.Sprintf("Created %s  %s\n%s", text(issue.Get("identifier")), text(issue.Get("title")), text(issue.Get("url")))}, nil
}

// projectAndMilestone are the ids a new issue goes in. A sub-issue follows its parent's project, and its milestone
// unless the project is another one: Linear does not copy them itself.
func (c *Client) projectAndMilestone(parent, projectName, milestoneName string) (project, milestone any, err error) {
	var inherited *Object
	if parent != "" {
		data, err := c.Query(parentQuery, map[string]any{"id": parent})
		if err != nil {
			return nil, nil, err
		}
		if inherited = asObject(data.Get("issue")); inherited == nil {
			return nil, nil, fmt.Errorf("unknown issue: %s", parent)
		}
	}
	found := asObject(inherited.Get("project"))
	if projectName != "" {
		if found, err = c.findProject(projectName); err != nil {
			return nil, nil, err
		}
	}
	if milestoneName != "" {
		if !truthy(found) {
			return nil, nil, fmt.Errorf("--milestone needs a project: give --project, or a --parent that is in one")
		}
		m, err := c.findMilestone(found, milestoneName)
		if err != nil {
			return nil, nil, err
		}
		return found.Get("id"), m.Get("id"), nil
	}
	if !truthy(found) {
		return nil, nil, nil
	}
	if found.Get("id") == asObject(inherited.Get("project")).Get("id") {
		milestone = asObject(inherited.Get("projectMilestone")).Get("id")
	}
	return found.Get("id"), milestone, nil
}

// SetStatus sets an issue's status. The name is resolved before anything is written, so an unknown one changes
// nothing. With withSteps the sub-issues that are not Done, Canceled or Duplicate go first, in the app's order, then the issue.
func (c *Client) SetStatus(issue, status string, withSteps bool) (*Result, error) {
	team, err := c.teamOfIssue(issue)
	if err != nil {
		return nil, err
	}
	target, err := resolveItem(nodes(team.Get("states")), status, "status")
	if err != nil {
		return nil, err
	}
	ids := []string{issue}
	if withSteps {
		data, err := c.Query(issueQuery, map[string]any{"id": issue})
		if err != nil {
			return nil, err
		}
		node := asObject(data.Get("issue"))
		if node == nil {
			return nil, fmt.Errorf("unknown issue: %s", issue)
		}
		var steps []string
		for _, s := range inAppOrder(nodes(node.Get("children"))) {
			s := asObject(s)
			if !slices.Contains(closedTypes, text(asObject(s.Get("state")).Get("type"))) {
				steps = append(steps, text(s.Get("identifier")))
			}
		}
		ids = append(steps, issue)
	}
	changed := []any{}
	var lines []string
	for _, id := range ids {
		node, err := c.update(id, map[string]any{"stateId": target.Get("id")})
		if err != nil {
			return nil, err
		}
		changed = append(changed, node)
		lines = append(lines, fmt.Sprintf("%s is now %s", text(node.Get("identifier")), text(asObject(node.Get("state")).Get("name"))))
	}
	if !withSteps {
		return &Result{changed[0], lines[0]}, nil
	}
	return &Result{changed, join(lines, "\n")}, nil
}

// SetPriority sets an issue's priority: urgent, high, medium, low or none.
func (c *Client) SetPriority(issue, level string) (*Result, error) {
	number, err := priorityNumber(level)
	if err != nil {
		return nil, err
	}
	node, err := c.update(issue, map[string]any{"priority": number})
	if err != nil {
		return nil, err
	}
	return &Result{node, fmt.Sprintf("%s priority is now %s", text(node.Get("identifier")), strings.ToLower(level))}, nil
}

const slugPrefix = "Plan slug: "

// withSlug is the description with `Plan slug: <slug>` as its first line, replacing one already there.
func withSlug(description, slug string) string {
	lines := strings.Split(description, "\n")
	if strings.HasPrefix(lines[0], slugPrefix) {
		lines = lines[1:]
	}
	rest := strings.Trim(join(lines, "\n"), "\n")
	if rest == "" {
		return slugPrefix + slug
	}
	return slugPrefix + slug + "\n\n" + rest
}

// SetSlug sets the `Plan slug:` first line of an issue's description.
func (c *Client) SetSlug(issue, slug string) (*Result, error) {
	data, err := c.Query(descriptionQuery, map[string]any{"id": issue})
	if err != nil {
		return nil, err
	}
	node := asObject(data.Get("issue"))
	if node == nil {
		return nil, fmt.Errorf("unknown issue: %s", issue)
	}
	description := ""
	if s, ok := node.Get("description").(string); ok {
		description = s
	}
	updated, err := c.update(issue, map[string]any{"description": withSlug(description, slug)})
	if err != nil {
		return nil, err
	}
	return &Result{updated, fmt.Sprintf("%s plan slug is now %s", text(updated.Get("identifier")), slug)}, nil
}

// Edit changes an issue's title and/or description (given inline or by file); nil means not given.
func (c *Client) Edit(issue string, title, description, descriptionFile *string) (*Result, error) {
	body, err := textOrFile(description, descriptionFile, "--description", "--description-file")
	if err != nil {
		return nil, err
	}
	changes := map[string]any{}
	if title != nil {
		changes["title"] = *title
	}
	if body != nil {
		changes["description"] = *body
	}
	if len(changes) == 0 {
		return nil, fmt.Errorf("nothing to change: give --title, --description or --description-file")
	}
	node, err := c.update(issue, changes)
	if err != nil {
		return nil, err
	}
	return &Result{node, fmt.Sprintf("%s  %s", text(node.Get("identifier")), text(node.Get("title")))}, nil
}

func (c *Client) setAssignee(issue string, id any) (*Result, error) {
	node, err := c.update(issue, map[string]any{"assigneeId": id})
	if err != nil {
		return nil, err
	}
	name := "nobody"
	if a := asObject(node.Get("assignee")); a.Has("name") {
		name = text(a.Get("name"))
	}
	return &Result{node, fmt.Sprintf("%s is assigned to %s", text(node.Get("identifier")), name)}, nil
}

// Assign assigns an issue to `me`, `owner` or a user's name, display name or email.
func (c *Client) Assign(issue, who string, env *Env) (*Result, error) {
	id, err := c.ResolveUser(who, env)
	if err != nil {
		return nil, err
	}
	return c.setAssignee(issue, id)
}

// Unassign clears an issue's assignee.
func (c *Client) Unassign(issue string) (*Result, error) { return c.setAssignee(issue, nil) }

func (c *Client) setDelegate(issue string, id any) (*Result, error) {
	node, err := c.update(issue, map[string]any{"delegateId": id})
	if err != nil {
		return nil, err
	}
	line := fmt.Sprintf("%s has no delegate", text(node.Get("identifier")))
	if d := asObject(node.Get("delegate")); truthy(d) {
		line = fmt.Sprintf("%s is delegated to %s", text(node.Get("identifier")), text(d.Get("name")))
	}
	return &Result{node, line}, nil
}

// Delegate delegates an issue to a user or app; the assignee stays.
func (c *Client) Delegate(issue, who string, env *Env) (*Result, error) {
	id, err := c.ResolveUser(who, env)
	if err != nil {
		return nil, err
	}
	return c.setDelegate(issue, id)
}

// Undelegate clears an issue's delegate.
func (c *Client) Undelegate(issue string) (*Result, error) { return c.setDelegate(issue, nil) }

// Comment adds a comment, given inline or by file; nil means not given.
func (c *Client) Comment(issue string, body, bodyFile *string) (*Result, error) {
	body_, err := textOrFile(body, bodyFile, "BODY", "--body-file")
	if err != nil {
		return nil, err
	}
	if body_ == nil {
		return nil, fmt.Errorf("give BODY or --body-file")
	}
	if _, err := c.Query(commentQuery, map[string]any{"input": map[string]any{"issueId": issue, "body": *body_}}); err != nil {
		return nil, err
	}
	r := NewObject()
	r.Set("issue", issue)
	return &Result{r, "Commented on " + issue}, nil
}

func (c *Client) changeLabel(issue, name, mutation, verb string) (*Result, error) {
	team, err := c.teamOfIssue(issue)
	if err != nil {
		return nil, err
	}
	label, err := resolveItem(nodes(team.Get("labels")), name, "label")
	if err != nil {
		return nil, err
	}
	if _, err := c.Query(mutation, map[string]any{"id": issue, "labelId": label.Get("id")}); err != nil {
		return nil, err
	}
	r := NewObject()
	r.Set("issue", issue)
	r.Set("label", label.Get("name"))
	return &Result{r, fmt.Sprintf("Label '%s' %s %s", text(label.Get("name")), verb, issue)}, nil
}

// LabelAdd adds a team label to an issue.
func (c *Client) LabelAdd(issue, name string) (*Result, error) {
	return c.changeLabel(issue, name, addLabelQuery, "added to")
}

// LabelRemove removes a label from an issue.
func (c *Client) LabelRemove(issue, name string) (*Result, error) {
	return c.changeLabel(issue, name, removeLabelQuery, "removed from")
}

// LabelCreate creates a team label; an existing one of the same name in any case is refused.
func (c *Client) LabelCreate(teamKey, name, color string) (*Result, error) {
	team, err := c.Team(teamKey)
	if err != nil {
		return nil, err
	}
	for _, n := range names(team.Get("labels")) {
		if strings.EqualFold(n, name) {
			return nil, fmt.Errorf("label '%s' already exists in team %s", name, teamKey)
		}
	}
	input := map[string]any{"teamId": team.Get("id"), "name": name}
	if color != "" {
		input["color"] = color
	}
	data, err := c.Query(createLabelQuery, map[string]any{"input": input})
	if err != nil {
		return nil, err
	}
	label := dig(data, "issueLabelCreate", "issueLabel")
	if label == nil {
		return nil, failf("Linear's reply was not understood")
	}
	return &Result{label, fmt.Sprintf("Created label '%s' in team %s", text(label.Get("name")), teamKey)}, nil
}

// ValidPriority says whether level names one of Linear's priorities (none, urgent, high, medium, low), in any case.
func ValidPriority(level string) bool {
	_, err := priorityNumber(level)
	return err == nil
}
