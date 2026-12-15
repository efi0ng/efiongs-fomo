package linear

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	projectNamesQuery = `query { projects(first: 100, includeArchived: true) {
  nodes { name url archivedAt } pageInfo { hasNextPage } } }`
	createProjectQuery = `mutation($input: ProjectCreateInput!) { projectCreate(input: $input) {
  success project { id name url } } }`
	issueFamilyQuery = `query($id: String!) { issue(id: $id) { identifier project { id name } projectMilestone { name }
  children(first: 100) { nodes { identifier project { id } projectMilestone { name } } } } }`
	createMilestoneQuery = `mutation($input: ProjectMilestoneCreateInput!) { projectMilestoneCreate(input: $input) {
  success projectMilestone { id name } } }`
	updateMilestoneQuery = `mutation($id: String!, $input: ProjectMilestoneUpdateInput!) {
  projectMilestoneUpdate(id: $id, input: $input) { success projectMilestone { id name } } }`
	relateQuery = `mutation($input: IssueRelationCreateInput!) { issueRelationCreate(input: $input) {
  success issueRelation { id type } } }`
)

// SummaryLimit is Linear's limit for a project's short summary, in characters.
const SummaryLimit = 255

// relateSentences say how the first issue stands to the second, by relation type.
var relateSentences = map[string]string{"blocks": "blocks", "duplicate": "duplicates", "related": "is related to"}

// RelationTypes are the types Relate takes.
var RelationTypes = []string{"blocks", "duplicate", "related"}

// issueFamily is the issue and its sub-issues, each with its project and milestone.
func (c *Client) issueFamily(issue string) ([]*Object, error) {
	data, err := c.Query(issueFamilyQuery, map[string]any{"id": issue})
	if err != nil {
		return nil, err
	}
	family := asObject(data.Get("issue"))
	if family == nil {
		return nil, fmt.Errorf("unknown issue: %s", issue)
	}
	out := []*Object{family}
	for _, child := range nodes(family.Get("children")) {
		out = append(out, asObject(child))
	}
	return out, nil
}

func (c *Client) updateAll(family []*Object, changes map[string]any) ([]any, []string, error) {
	done := []any{}
	var lines []string
	for _, i := range family {
		node, err := c.update(text(i.Get("identifier")), changes)
		if err != nil {
			return nil, nil, err
		}
		done = append(done, node)
		lines = append(lines, text(node.Get("identifier")))
	}
	return done, lines, nil
}

// SetProject puts an issue and its sub-issues in a project; Linear drops a milestone that moves with them.
func (c *Client) SetProject(issue, name string) (*Result, error) {
	project, err := c.findProject(name)
	if err != nil {
		return nil, err
	}
	family, err := c.issueFamily(issue)
	if err != nil {
		return nil, err
	}
	dropped := map[string]string{}
	for _, i := range family {
		if m := asObject(i.Get("projectMilestone")); truthy(m) && asObject(i.Get("project")).Get("id") != project.Get("id") {
			dropped[text(i.Get("identifier"))] = text(m.Get("name"))
		}
	}
	done, ids, err := c.updateAll(family, map[string]any{"projectId": project.Get("id")})
	if err != nil {
		return nil, err
	}
	for n, id := range ids {
		note := ""
		if m, ok := dropped[id]; ok {
			note = fmt.Sprintf(" (milestone '%s' dropped)", m)
		}
		ids[n] = fmt.Sprintf("%s is in project %s%s", id, text(project.Get("name")), note)
	}
	return &Result{done, join(ids, "\n")}, nil
}

// SetMilestone puts an issue and its sub-issues in a milestone of their project, or clears it.
func (c *Client) SetMilestone(issue, name string, clear bool) (*Result, error) {
	if (name != "") == clear {
		return nil, fmt.Errorf("give a milestone name, or --clear")
	}
	family, err := c.issueFamily(issue)
	if err != nil {
		return nil, err
	}
	project := asObject(family[0].Get("project"))
	if !truthy(project) {
		return nil, fmt.Errorf("%s is in no project (a milestone belongs to a project)", issue)
	}
	var milestone *Object
	var id any
	if !clear {
		if milestone, err = c.findMilestone(project, name); err != nil {
			return nil, err
		}
		id = milestone.Get("id")
	}
	done, ids, err := c.updateAll(family, map[string]any{"projectMilestoneId": id})
	if err != nil {
		return nil, err
	}
	for n, i := range ids {
		if clear {
			ids[n] = i + " has no milestone"
		} else {
			ids[n] = fmt.Sprintf("%s is in milestone '%s'", i, text(milestone.Get("name")))
		}
	}
	return &Result{done, join(ids, "\n")}, nil
}

// refuseTaken refuses a milestone name that another milestone of the project has, in any case; a case-only change
// of the milestone `same` is not a clash.
func refuseTaken(project *Object, milestones []any, name string, same *Object) error {
	for _, m := range milestones {
		if m := asObject(m); strings.EqualFold(text(m.Get("name")), name) && m != same {
			return fmt.Errorf("milestone '%s' already exists in project %s", name, text(project.Get("name")))
		}
	}
	return nil
}

// MilestoneCreate creates a milestone after the project's existing ones.
func (c *Client) MilestoneCreate(projectName, name, description, targetDate string) (*Result, error) {
	project, err := c.findProject(projectName)
	if err != nil {
		return nil, err
	}
	milestones, err := c.projectMilestones(project)
	if err != nil {
		return nil, err
	}
	if err := refuseTaken(project, milestones, name, nil); err != nil {
		return nil, err
	}
	input := map[string]any{"projectId": project.Get("id"), "name": name}
	if description != "" {
		input["description"] = description
	}
	if targetDate != "" {
		input["targetDate"] = targetDate
	}
	if len(milestones) > 0 {
		last := sortOrder(milestones[0])
		for _, m := range milestones {
			last = max(last, sortOrder(m))
		}
		input["sortOrder"] = last + 1000
	}
	data, err := c.Query(createMilestoneQuery, map[string]any{"input": input})
	if err != nil {
		return nil, err
	}
	made := dig(data, "projectMilestoneCreate", "projectMilestone")
	if made == nil {
		return nil, failf("Linear's reply was not understood")
	}
	return &Result{made, fmt.Sprintf("Created milestone '%s' in project %s", text(made.Get("name")), text(project.Get("name")))}, nil
}

// ProjectCreate creates a project in one or more teams. Nothing is sent to create it unless the summary fits, every
// team exists, the project list is whole and no project (archived ones too) has the name in any case.
func (c *Client) ProjectCreate(name string, teamKeys []string, description string) (*Result, error) {
	if n := utf8.RuneCountInString(description); n > SummaryLimit {
		return nil, fmt.Errorf("the summary is %d characters; Linear's limit is %d", n, SummaryLimit)
	}
	var teams []*Object
	for _, key := range teamKeys {
		team, err := c.Team(key)
		if err != nil {
			return nil, err
		}
		teams = append(teams, team)
	}
	data, err := c.Query(projectNamesQuery, nil)
	if err != nil {
		return nil, err
	}
	listed := asObject(data.Get("projects"))
	if truthy(asObject(listed.Get("pageInfo")).Get("hasNextPage")) {
		return nil, fmt.Errorf("more than 100 projects: the name check cannot be complete, nothing created")
	}
	for _, p := range nodes(listed) {
		p := asObject(p)
		if !strings.EqualFold(text(p.Get("name")), name) {
			continue
		}
		if truthy(p.Get("archivedAt")) {
			return nil, fmt.Errorf("archived project '%s' exists: %s", text(p.Get("name")), text(p.Get("url")))
		}
		return nil, fmt.Errorf("project '%s' already exists", text(p.Get("name")))
	}
	var ids []any
	var keys []string
	for _, t := range teams {
		ids = append(ids, t.Get("id"))
		keys = append(keys, text(t.Get("key")))
	}
	input := map[string]any{"name": name, "teamIds": ids}
	if description != "" {
		input["description"] = description
	}
	data, err = c.Query(createProjectQuery, map[string]any{"input": input})
	if err != nil {
		return nil, err
	}
	made := dig(data, "projectCreate", "project")
	if made == nil {
		return nil, failf("Linear's reply was not understood")
	}
	return &Result{made, fmt.Sprintf("Created project '%s' in teams %s\n%s", text(made.Get("name")), join(keys, ", "), text(made.Get("url")))}, nil
}

// MilestoneRename renames a milestone; another milestone's name in any case is refused.
func (c *Client) MilestoneRename(projectName, oldName, newName string) (*Result, error) {
	project, err := c.findProject(projectName)
	if err != nil {
		return nil, err
	}
	milestones, err := c.projectMilestones(project)
	if err != nil {
		return nil, err
	}
	milestone, err := resolveItem(milestones, oldName, "milestone")
	if err != nil {
		return nil, err
	}
	if err := refuseTaken(project, milestones, newName, milestone); err != nil {
		return nil, err
	}
	data, err := c.Query(updateMilestoneQuery, map[string]any{"id": milestone.Get("id"), "input": map[string]any{"name": newName}})
	if err != nil {
		return nil, err
	}
	renamed := dig(data, "projectMilestoneUpdate", "projectMilestone")
	if renamed == nil {
		return nil, failf("Linear's reply was not understood")
	}
	return &Result{renamed, fmt.Sprintf("Renamed milestone '%s' to '%s'", text(milestone.Get("name")), text(renamed.Get("name")))}, nil
}

// Relate relates two issues: kind is one of RelationTypes.
func (c *Client) Relate(issue, other, kind string) (*Result, error) {
	if _, err := c.Query(relateQuery, map[string]any{"input": map[string]any{"issueId": issue, "relatedIssueId": other, "type": kind}}); err != nil {
		return nil, err
	}
	r := NewObject()
	r.Set("issue", issue)
	r.Set("other", other)
	r.Set("type", kind)
	return &Result{r, fmt.Sprintf("%s %s %s", issue, relateSentences[kind], other)}, nil
}
