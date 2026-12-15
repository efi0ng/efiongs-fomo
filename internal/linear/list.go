package linear

import (
	"errors"
	"fmt"
	"strings"
)

// ListOptions are the filters of a list. Labels all have to match. The last three are opt-in reads: without them a
// list is one page of at most 100 issues with the fields the text form needs.
type ListOptions struct {
	Team      string
	Status    string
	Labels    []string
	TopLevel  bool
	Delegate  string
	Project   string
	Milestone string
	// OpenOnly leaves out issues that are Done or Canceled (by status type, not name).
	OpenOnly bool
	// AllPages follows the cursor until the last page.
	AllPages bool
	// Full adds description, url, createdAt, the status type and the first 50 comment bodies of each issue.
	Full bool
}

const (
	listFields = `identifier title state { name%s } labels { nodes { name } } projectMilestone { name }`
	fullFields = ` description url createdAt comments(first: 50) { nodes { body } }`
)

func listQuery(full bool, pageSize int) string {
	fields := fmt.Sprintf(listFields, "")
	if full {
		fields = fmt.Sprintf(listFields, " type") + fullFields
	}
	return fmt.Sprintf(`query($filter: IssueFilter, $after: String) { issues(filter: $filter, first: %d, after: $after) {
  nodes { %s }
  pageInfo { hasNextPage endCursor } } }`, pageSize, fields)
}

func (o ListOptions) filter(c *Client, env *Env) (map[string]any, error) {
	flt := map[string]any{"team": map[string]any{"key": map[string]any{"eq": o.Team}}}
	state := map[string]any{}
	if o.Status != "" {
		state["name"] = map[string]any{"eqIgnoreCase": o.Status}
	}
	if o.OpenOnly {
		state["type"] = map[string]any{"nin": []string{"completed", "canceled"}}
	}
	if len(state) > 0 {
		flt["state"] = state
	}
	switch len(o.Labels) {
	case 0:
	case 1:
		flt["labels"] = map[string]any{"name": map[string]any{"eqIgnoreCase": o.Labels[0]}}
	default:
		var all []any
		for _, l := range o.Labels {
			all = append(all, map[string]any{"labels": map[string]any{"name": map[string]any{"eqIgnoreCase": l}}})
		}
		flt["and"] = all
	}
	if o.TopLevel {
		flt["parent"] = map[string]any{"null": true}
	}
	if o.Delegate != "" {
		id, err := c.ResolveUser(o.Delegate, env)
		if err != nil {
			return nil, err
		}
		flt["delegate"] = map[string]any{"id": map[string]any{"eq": id}}
	}
	if o.Milestone != "" && o.Project == "" {
		return nil, errors.New("--milestone needs --project (a milestone belongs to a project)")
	}
	if o.Project != "" {
		project, err := c.findProject(o.Project)
		if err != nil {
			return nil, err
		}
		flt["project"] = map[string]any{"id": map[string]any{"eq": project.Get("id")}}
		if o.Milestone != "" {
			m, err := c.findMilestone(project, o.Milestone)
			if err != nil {
				return nil, err
			}
			flt["projectMilestone"] = map[string]any{"id": map[string]any{"eq": m.Get("id")}}
		}
	}
	return flt, nil
}

// List is a team's issues. A page holds 100, or 50 with Full (each carries up to 50 comments).
func (c *Client) List(o ListOptions, env *Env) ([]any, error) {
	flt, err := o.filter(c, env)
	if err != nil {
		return nil, err
	}
	pageSize := 100
	if o.Full {
		pageSize = 50
	}
	query := listQuery(o.Full, pageSize)
	out := []any{}
	var after any
	for {
		data, err := c.Query(query, map[string]any{"filter": flt, "after": after})
		if err != nil {
			return nil, err
		}
		page := asObject(data.Get("issues"))
		out = append(out, nodes(page)...)
		info := asObject(page.Get("pageInfo"))
		cursor, _ := info.Get("endCursor").(string)
		if !o.AllPages || !truthy(info.Get("hasNextPage")) || cursor == "" {
			return out, nil
		}
		after = cursor
	}
}

// FormatList is the issues' text form, one line each.
func FormatList(issues []any) string {
	var lines []string
	for _, n := range issues {
		n := asObject(n)
		line := issueLine(n)
		if m := asObject(n.Get("projectMilestone")); truthy(m.Get("name")) {
			line += fmt.Sprintf("  [milestone: %s]", text(m.Get("name")))
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "(no issues)"
	}
	return strings.Join(lines, "\n")
}

// PageCount is how many pages of size issues a list of total issues takes (a partly filled last page counts).
func PageCount(total, size int) int {
	return total / size
}
