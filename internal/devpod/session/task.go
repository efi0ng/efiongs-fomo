// Package session starts the agent session on a dev pod after `up` has set it up: the first prompt, the Factory's
// launcher on the pod (fomosession.sh), and where it runs (Herdr where `hc` is on the caller's path, else tmux over ssh).
// It also lets Herdr forget the machines of pods that are gone.
package session

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	keyRe  = regexp.MustCompile(`^[A-Za-z]+-[0-9]+$`)
)

// Task is what a session is for: a plan to orchestrate, or an issue's quick fix with the owner's words. Its name names the
// pod's request, the Herdr space and tab and the tmux session. Whoever else starts a session (a target, not only a pod)
// builds its prompt from a Task.
type Task struct{ name, key, words string }

// ForPlan is the task of orchestrating a plan: the plan must be a slug.
func ForPlan(plan string) (Task, error) {
	if !slugRe.MatchString(plan) {
		return Task{}, fmt.Errorf("the plan %q must be a slug: lower-case letters, digits and hyphens", plan)
	}
	return Task{name: plan}, nil
}

// ForQuickFix is the task of a quick fix for an issue key such as ABC-123, with the owner's words (never empty). The task
// is named by the key in lower case.
func ForQuickFix(key, words string) (Task, error) {
	switch {
	case !keyRe.MatchString(key):
		return Task{}, fmt.Errorf("--quick-fix needs an issue key such as ABC-123, not %q", key)
	case strings.TrimSpace(words) == "":
		return Task{}, errors.New("--quick-fix needs the owner's words (--words)")
	}
	return Task{name: strings.ToLower(key), key: strings.ToUpper(key), words: words}, nil
}

// Name is the plan's name, or the key in lower case.
func (t Task) Name() string { return t.name }

const place = "This is a dev pod: the owner is not at the keyboard, and your work ends when the pull request is submitted. Do not watch it, and leave nothing running: the pod removes itself."

// Prompt is the session's first prompt: the Factory's own words for the task, then the project's note. The owner's words are
// text in it and nothing else: no shell sees it, it reaches the harness as one argument.
func (t Task) Prompt(note string) string {
	var p string
	if t.key != "" {
		p = fmt.Sprintf("Make the quick fix for %s with the efiongs-fomo-quick-fix skill (Claude Code names it fomo:efiongs-fomo-quick-fix). The owner's word for it: \"%s\". %s", t.key, t.words, place)
	} else {
		p = fmt.Sprintf("Orchestrate the plan %s with the efiongs-fomo-orchestration skill (Claude Code names it fomo:efiongs-fomo-orchestration). %s "+
			"If the plan is In Review already, its landing may have failed: its comments name the pull request. When it did not land, read why on the pull request, "+
			"make the plan's worktree (it carries on from the pushed branch), fix it and submit again; otherwise stop and say so.", t.name, place)
	}
	if note = strings.TrimSpace(note); note != "" {
		p += "\n\n" + note
	}
	return p
}

// IsPlan is whether the task is orchestrating a plan (a quick fix is not: it has no plan worktree).
func (t Task) IsPlan() bool { return t.key == "" }
