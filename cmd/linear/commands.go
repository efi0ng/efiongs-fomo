package main

import (
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// guideLine ends the help of the commands that write prose.
const guideLine = "Guide: efiongs-fomo-prose/references/issue-writing.md"

// options hold every flag of every command; a command registers the ones it takes.
type options struct {
	team, label, project, status, delegate, milestone, parent, assignee, priority string
	color, targetDate, relType, description, plainTitle                           string
	labels, teams, languages                                                      listFlag
	topLevel, open, allPages, full, withSteps, clear                              bool
	title, file, desc                                                             optString
}

// listFlag is a repeatable string option.
type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

// optString is a string option that knows whether it was given, as an empty value differs from none.
type optString struct {
	value string
	set   bool
}

func (s *optString) String() string { return s.value }
func (s *optString) Set(v string) error {
	s.value, s.set = v, true
	return nil
}

func (s *optString) ptr() *string {
	if !s.set {
		return nil
	}
	return &s.value
}

// command is one sub-command: its help, its positional arguments (a trailing "?" marks an optional one), the
// options it requires and what it runs.
type command struct {
	name, help, epilog string
	args               []string
	required           []string
	flags              func(fs *flag.FlagSet, o *options)
	run                func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error)
}

func teamFlag(fs *flag.FlagSet, o *options) { fs.StringVar(&o.team, "team", "", "team key, e.g. ABC") }

func projectFlag(fs *flag.FlagSet, o *options) {
	fs.StringVar(&o.project, "project", "", "project name (any case)")
}

const (
	whoHelp   = "'me', 'owner', or a user's name, display name or email"
	issueHelp = "issue identifier, e.g. ABC-12"
)

// arg returns the optional positional argument at i, or nil when it was not given.
func arg(a []string, i int) *string {
	if i >= len(a) {
		return nil
	}
	return &a[i]
}

var commands = []command{
	{name: "check-setup", help: "check the login works and the team has the statuses and labels the workflow needs (read only)",
		required: []string{"team"},
		flags: func(fs *flag.FlagSet, o *options) {
			teamFlag(fs, o)
			fs.StringVar(&o.label, "label", "", "the project label too, when the project uses one")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			r, err := c.CheckSetup(o.team, o.label)
			if err != nil {
				return nil, err
			}
			return &linear.Result{Data: r, Text: linear.FormatCheckSetup(r)}, nil
		}},
	{name: "team", help: "show a team's statuses and labels", required: []string{"team"},
		flags: teamFlag,
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			r, err := c.Team(o.team)
			if err != nil {
				return nil, err
			}
			return &linear.Result{Data: r, Text: linear.FormatTeam(r)}, nil
		}},
	{name: "show", help: "show an issue with its project, relations, attachments, sub-issues and comments",
		args: []string{"ISSUE"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			r, err := c.Show(a[0])
			if err != nil {
				return nil, err
			}
			return &linear.Result{Data: r, Text: linear.FormatIssue(r)}, nil
		}},
	{name: "list", help: "list a team's issues", required: []string{"team"},
		flags: func(fs *flag.FlagSet, o *options) {
			teamFlag(fs, o)
			fs.StringVar(&o.status, "status", "", "only issues in this status (name in any case)")
			fs.Var(&o.labels, "label", "only issues with this label (name in any case); repeat for issues that have every one")
			fs.BoolVar(&o.topLevel, "top-level", false, "leave out sub-issues")
			fs.StringVar(&o.delegate, "delegate", "", "only issues delegated to "+whoHelp)
			fs.StringVar(&o.project, "project", "", "only issues in this project (name in any case)")
			fs.StringVar(&o.milestone, "milestone", "", "only issues in this milestone of --project (name in any case)")
			fs.BoolVar(&o.open, "open", false, "leave out issues that are Done, Canceled or Duplicate")
			fs.BoolVar(&o.allPages, "all-pages", false, "read every page, not only the first 100 issues")
			fs.BoolVar(&o.full, "full", false, "add description, url, createdAt, the status type and the first 50 comment bodies "+
				"of each issue (shown by --json; 50 issues a page)")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			r, err := c.List(linear.ListOptions{Team: o.team, Status: o.status, Labels: o.labels, TopLevel: o.topLevel,
				Delegate: o.delegate, Project: o.project, Milestone: o.milestone, OpenOnly: o.open, AllPages: o.allPages,
				Full: o.full}, env)
			if err != nil {
				return nil, err
			}
			return &linear.Result{Data: r, Text: linear.FormatList(r)}, nil
		}},
	{name: "create", help: "create an issue (a sub-issue with --parent)", epilog: guideLine, args: []string{"TITLE"},
		required: []string{"team"},
		flags: func(fs *flag.FlagSet, o *options) {
			teamFlag(fs, o)
			fs.Var(&o.desc, "description", "the description")
			fs.Var(&o.file, "description-file", "read the description from this UTF-8 file")
			fs.StringVar(&o.parent, "parent", "", "parent issue identifier")
			fs.Var(&o.labels, "label", "label name (repeatable)")
			fs.StringVar(&o.status, "status", "", "the status name")
			fs.StringVar(&o.assignee, "assignee", "", whoHelp)
			fs.StringVar(&o.priority, "priority", "", "urgent, high, medium, low or none")
			projectFlag(fs, o)
			fs.StringVar(&o.milestone, "milestone", "", "milestone name in the issue's project (any case)")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Create(linear.CreateOptions{Team: o.team, Title: a[0], Description: o.desc.ptr(),
				DescriptionFile: o.file.ptr(), Parent: o.parent, Labels: o.labels, Status: o.status,
				Assignee: o.assignee, Priority: o.priority, Project: o.project, Milestone: o.milestone}, env)
		}},
	{name: "priority", help: "set an issue's priority", args: []string{"ISSUE", "LEVEL"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.SetPriority(a[0], a[1])
		}},
	{name: "status", help: "set an issue's status", args: []string{"ISSUE", "STATUS"},
		flags: func(fs *flag.FlagSet, o *options) {
			fs.BoolVar(&o.withSteps, "with-steps", false, "also set its sub-issues that are not Done, Canceled or Duplicate, then the issue")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.SetStatus(a[0], a[1], o.withSteps)
		}},
	{name: "slug", help: "set the 'Plan slug:' first line of an issue's description", args: []string{"ISSUE", "SLUG"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.SetSlug(a[0], a[1])
		}},
	{name: "edit", help: "change an issue's title and/or description", args: []string{"ISSUE"},
		flags: func(fs *flag.FlagSet, o *options) {
			fs.Var(&o.title, "title", "the new title")
			fs.Var(&o.desc, "description", "the new description")
			fs.Var(&o.file, "description-file", "read the new description from this UTF-8 file")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Edit(a[0], o.title.ptr(), o.desc.ptr(), o.file.ptr())
		}},
	{name: "attach", help: "upload a file and add it to an issue's attachments", args: []string{"ISSUE", "PATH"},
		flags: func(fs *flag.FlagSet, o *options) {
			fs.StringVar(&o.plainTitle, "title", "", "attachment title (default: the file name)")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Attach(a[0], a[1], o.plainTitle)
		}},
	{name: "link", help: "add a link to an issue's attachments (again with the same address: one link, new title)",
		args: []string{"ISSUE", "URL"}, required: []string{"title"},
		flags: func(fs *flag.FlagSet, o *options) { fs.StringVar(&o.plainTitle, "title", "", "link title") },
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Link(a[0], a[1], o.plainTitle)
		}},
	{name: "unlink", help: "remove the attachment at an address from an issue", args: []string{"ISSUE", "URL"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Unlink(a[0], a[1])
		}},
	{name: "project", help: "put an issue and its sub-issues in a project", args: []string{"ISSUE", "NAME"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.SetProject(a[0], a[1])
		}},
	{name: "milestone", help: "put an issue and its sub-issues in a milestone of their project, or --clear it",
		args: []string{"ISSUE", "NAME?"},
		flags: func(fs *flag.FlagSet, o *options) {
			fs.BoolVar(&o.clear, "clear", false, "remove the milestone instead")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			name := ""
			if n := arg(a, 1); n != nil {
				name = *n
			}
			return c.SetMilestone(a[0], name, o.clear)
		}},
	{name: "milestones", help: "list a project's milestones with their progress", required: []string{"project"},
		flags: projectFlag,
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			r, err := c.Milestones(o.project)
			if err != nil {
				return nil, err
			}
			return &linear.Result{Data: r, Text: linear.FormatMilestones(r)}, nil
		}},
	{name: "project-create", help: "create a project in one or more teams", args: []string{"NAME"}, required: []string{"team"},
		flags: func(fs *flag.FlagSet, o *options) {
			fs.Var(&o.teams, "team", "team key; repeat for a project in several teams")
			fs.StringVar(&o.description, "description", "", "the project's short summary (255 characters at most)")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.ProjectCreate(a[0], o.teams, o.description)
		}},
	{name: "milestone-create", help: "create a project milestone (after the existing ones)", args: []string{"NAME"},
		required: []string{"project"},
		flags: func(fs *flag.FlagSet, o *options) {
			projectFlag(fs, o)
			fs.StringVar(&o.description, "description", "", "the milestone's description")
			fs.StringVar(&o.targetDate, "target-date", "", "YYYY-MM-DD")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.MilestoneCreate(o.project, a[0], o.description, o.targetDate)
		}},
	{name: "milestone-rename", help: "rename a project milestone", args: []string{"OLD", "NEW"}, required: []string{"project"},
		flags: projectFlag,
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.MilestoneRename(o.project, a[0], a[1])
		}},
	{name: "relate", help: "relate two issues (ISSUE blocks/duplicates/is related to OTHER)", args: []string{"ISSUE", "OTHER"},
		flags: func(fs *flag.FlagSet, o *options) {
			fs.StringVar(&o.relType, "type", "related", "one of "+strings.Join(linear.RelationTypes, ", "))
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			if !slices.Contains(linear.RelationTypes, o.relType) {
				return nil, usageError(fmt.Sprintf("--type must be one of %s", strings.Join(linear.RelationTypes, ", ")))
			}
			return c.Relate(a[0], a[1], o.relType)
		}},
	{name: "move", help: "move an issue and its sub-issues to another team (prints the new keys)", args: []string{"ISSUE", "TEAM"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Move(a[0], a[1])
		}},
	{name: "assign", help: "assign an issue to a user", args: []string{"ISSUE", "WHO"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Assign(a[0], a[1], env)
		}},
	{name: "unassign", help: "clear an issue's assignee", args: []string{"ISSUE"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Unassign(a[0])
		}},
	{name: "delegate", help: "delegate an issue to a user or app (the assignee stays)", args: []string{"ISSUE", "WHO"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Delegate(a[0], a[1], env)
		}},
	{name: "undelegate", help: "clear an issue's delegate", args: []string{"ISSUE"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Undelegate(a[0])
		}},
	{name: "comment", help: "add a comment", epilog: guideLine, args: []string{"ISSUE", "BODY?"},
		flags: func(fs *flag.FlagSet, o *options) {
			fs.Var(&o.file, "body-file", "read the comment from this UTF-8 file, in place of BODY")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.Comment(a[0], arg(a, 1), o.file.ptr())
		}},
	{name: "file-advisories", help: "file a dependency check's advisories (a JSON list of {id, package, tool, detail}) as comments or a new Backlog issue",
		epilog: "An advisory an open issue of the team names (title, description or first 50 comments) is skipped. The rest go, per tool, as a\n" +
			"comment on the open issue titled 'Deal with <language> dependency advisories' (its date ignored), else into a new Backlog issue\n" +
			"of that title and today's date. Nothing is written when nothing is new.",
		args: []string{"FILE"}, required: []string{"team"},
		flags: func(fs *flag.FlagSet, o *options) {
			teamFlag(fs, o)
			fs.StringVar(&o.label, "label", "", "the label a new issue gets")
			fs.Var(&o.languages, "language", "TOOL=LANGUAGE names the language of a tool's issue; repeat (govulncheck=Go is built in)")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			languages := map[string]string{}
			maps.Copy(languages, linear.DefaultLanguages)
			for _, l := range o.languages {
				tool, language, ok := strings.Cut(l, "=")
				if !ok || tool == "" || language == "" {
					return nil, usageError("--language is TOOL=LANGUAGE, not " + l)
				}
				languages[tool] = language
			}
			return c.FileAdvisories(a[0], linear.AdvisoryOptions{Team: o.team, Label: o.label, Languages: languages}, env)
		}},
	{name: "label-add", help: "add a label to an issue", args: []string{"ISSUE", "NAME"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.LabelAdd(a[0], a[1])
		}},
	{name: "label-remove", help: "remove a label from an issue", args: []string{"ISSUE", "NAME"},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.LabelRemove(a[0], a[1])
		}},
	{name: "label-create", help: "create a team label", args: []string{"NAME"}, required: []string{"team"},
		flags: func(fs *flag.FlagSet, o *options) {
			teamFlag(fs, o)
			fs.StringVar(&o.color, "color", "", "hex colour, e.g. #e5484d")
		},
		run: func(c *linear.Client, o *options, a []string, env *linear.Env) (*linear.Result, error) {
			return c.LabelCreate(o.team, a[0], o.color)
		}},
}
