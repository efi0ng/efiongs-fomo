---
name: efiongs-fomo-linear
description: "Use when you must read or change Linear issues: the client (standard library, no MCP server) and the plan conventions."
---

# Linear client

How a plan's issues, statuses and labels are used is in `references/conventions.md`. What an issue or a comment holds is in `efiongs-fomo-prose`.

One script, `scripts/linear.py` in this skill's folder, talks to `https://api.linear.app/graphql`. Run it from the
project root with the Python the project uses, giving the path to the script in the folder where the
project installed this skill (`<this skill's folder>` below):

```
python <this skill's folder>/scripts/linear.py [--json] <command> ...
```

## Login

Two logins, both read from the environment, else from the files `SECRETS_FILES` names, else from `.env`
in the current directory (the first found wins). `SECRETS_FILES` (the environment, else the `.env`) is a list of
paths separated by `;`, `%VAR%` and `~` expanded, the later file winning; empty or absent means none, and a
missing file is skipped. All files hold `KEY=VALUE` lines (`#` comments, blank lines, matching quotes; a line
outside that is refused by its number, never its text). With `LINEAR_CLIENT_ID` and `LINEAR_CLIENT_SECRET` set, the client logs in as that
OAuth app (`client_credentials`, scope `read,write,app:assignable`) and sends `Authorization: Bearer
<token>`. The token lasts 30 days and cannot be refreshed; it is cached per client id in
`%LOCALAPPDATA%\efiongs-fomo-linear` (else `~/.cache/efiongs-fomo-linear`), renewed shortly before it expires and
after a 401. Otherwise it uses the personal API key `LINEAR_API_KEY`, sent bare. One login per machine or
agent. Never print, log or commit a key, secret or token; errors never include them.

`me` is whoever the login belongs to. `owner` (in `assign` and `--assignee`) is the user named by
`LINEAR_OWNER` (a name, display name or email), so scripts need not know who the owner is.

## Commands

A team is always named by key (`--team ABC`); nothing is built in. Issues are identifiers such
as `ABC-12`. Status and label names match case-insensitively against the issue's team.

| Command | Does |
| --- | --- |
| `team --team KEY` | Show the team's statuses and labels (read-only check) |
| `check-setup --team KEY [--label LABEL]` | Read only: the login works, and the team has the statuses (Backlog, Todo, Refined, In Progress, In Review, Done, Canceled) and the labels (`refining`, `needs owner`, `escaped`, and LABEL when given); prints names only and exits 1 naming whatever is missing, or the login's fault |
| `show ISSUE` | Show an issue with parent, project and milestone, relations (both ways), attachments (title and link), sub-issues (in the Linear app's order when ordered by priority) and comments |
| `list --team KEY [--status NAME] [--label NAME] [--top-level] [--delegate WHO] [--project NAME] [--milestone NAME]` | List issues (first 100); `--top-level` leaves out sub-issues; `--delegate` keeps those delegated to WHO; `--project` and `--milestone` (which needs `--project`) keep those in them; an issue with a milestone is listed with `[milestone: NAME]` |
| `create --team KEY TITLE [--description T \| --description-file PATH] [--parent ISSUE] [--label NAME]... [--status NAME] [--assignee WHO] [--priority LEVEL] [--project NAME] [--milestone NAME]` | Create an issue, or a sub-issue with `--parent`. The file is UTF-8 (a BOM is dropped); a missing or empty file is refused. A sub-issue gets its parent's project and milestone (Linear copies neither) unless `--project` / `--milestone` say otherwise; `--milestone` is matched in the issue's project and needs one (`--project`, or the parent's) |
| `status ISSUE NAME [--with-steps]` | Set the status. `--with-steps` sets every sub-issue that is not Done or Canceled (in `show` order), then the issue itself, and prints one line per issue changed; an unknown status changes nothing |
| `priority ISSUE LEVEL` | Set the priority |
| `slug ISSUE SLUG` | Make `Plan slug: SLUG` the description's first line (replaces an existing one) |
| `edit ISSUE [--title T] [--description T \| --description-file PATH]` | Change the title and/or description in place (at least one; the file is UTF-8, for long markdown); prints the identifier and title |
| `attach ISSUE PATH [--title T]` | Upload a file and add it to the issue's attachments (not a comment); the title defaults to the file name, the type comes from the extension; a missing file uploads nothing |
| `link ISSUE URL --title T` | Add a link to the issue's attachments; run again with the same address it leaves one link (the title is updated) |
| `project ISSUE NAME` | Put the issue and all its sub-issues in the project (name in any case; an unknown name lists the known ones); prints each issue it set, and says when an issue's milestone was dropped by the move (Linear drops it when the project changes) |
| `milestone ISSUE NAME` / `milestone ISSUE --clear` | Put the issue and all its sub-issues in the milestone (name in any case, matched in the issue's project; an unknown name lists the known ones), or remove it from all of them; an issue in no project is an error; prints each issue it set |
| `milestones --project NAME` | List the project's milestones in its order, each with its progress in percent (read-only) |
| `project-create NAME --team KEY [--team KEY]... [--description T]` | Create a project in one or more teams, `--description` its short summary (255 characters at most); refuses an unknown team key, a name any project has (archived ones too, in any case) and a workspace of over 100 projects |
| `milestone-create --project NAME NAME [--description T] [--target-date YYYY-MM-DD]` | Create a milestone after the project's others (refuses a name it already has, in any case) |
| `milestone-rename --project NAME OLD NEW` | Rename a milestone (refuses a NEW another milestone has; a case-only change is fine; an unknown OLD lists the known ones). There is no reorder or delete |
| `relate ISSUE OTHER [--type related\|blocks\|duplicate]` | Relate two issues (default `related`; `blocks`: ISSUE blocks OTHER; `duplicate`: ISSUE duplicates OTHER) |
| `assign ISSUE WHO` / `unassign ISSUE` | Set or clear the assignee |
| `delegate ISSUE WHO` / `undelegate ISSUE` | Set or clear the delegate (the agent doing the work; the assignee stays the owner) |
| `comment ISSUE (BODY \| --body-file PATH)` | Add a comment; the file is UTF-8 (a BOM is dropped), so line breaks need no shell quoting |
| `label-add ISSUE NAME` / `label-remove ISSUE NAME` | Add or remove a label |
| `label-create --team KEY NAME [--color #hex]` | Create a team label (refuses an existing name) |

`WHO` is `me` (the user the login belongs to), `owner` (the user named by `LINEAR_OWNER`) or one active user's name, display name or email; an
exact match wins, else a unique part of one. A name matching several users is an error that lists
them.

Apps cannot be assignees, so work given to an app is a delegation, separate from the assignee. `show` prints
`Delegate: NAME` when there is one. `viewer.assignedIssues` does not include delegated issues; use `list --delegate`.
A list right after a delegation may lag by a few seconds: Linear's filter catches up, so retry before trusting an
empty result.

`LEVEL` is `urgent`, `high`, `medium`, `low` or `none` (Linear's own priorities); `show` prints it as `Priority: ...`.

`--json` (before the command) prints the raw result instead of text.

## From Python

A project script imports the file by path and calls its functions with a transport from
`environment_transport(os.environ)`: `open_issues(transport, team_key)` (all issues not Done or Canceled,
with description and each issue's first 50 comment bodies; `state.type` tells Backlog/Todo/Refined (not started) from started), `labelled_issues(transport, team_key, labels)` (a team's issues in any status that carry every given label, paged past 100: identifier, title, status name and `createdAt` as Linear's ISO string), `create_issue(...)` (with `priority=` as one of those levels) and
`add_comment(transport, issue, body)`. `LINEAR_API_URL`, if set, replaces the API address (a test points it at a
stand-in server); then no login is read, and an address other than Linear's is only ever sent the made-up login `stand-in`.

## Failures

One line on stderr beginning `error:` and exit code 1: missing key, GraphQL or HTTP errors,
unknown team, issue, status or label (the message lists the known names).

## Stand-in for trials

`scripts/linear_stand_in.py` is a stand-in Linear for trials and whole-session checks, never for real work: `load
--state S.json --from SHOW.json ... [--team-from TEAM.json]` fills a state file from the real client's `--json show` of a
plan and its steps (and `--json team --team KEY`); `serve --state S.json [--port N]` answers on loopback. Run the client
with `LINEAR_API_URL` in the environment pointing at it: it then reads no login and sends no real key or token. It answers project creation (`project-create`) and lists projects; the other
project and milestone commands answer "not supported"; the state file records what the run wrote. In-process tests use the client's stand-in transport
instead. Changed `linear.py`? Run `workflow/tests/linear` of `efi0ng/efiongs-fomo` (its `check` runs them).
