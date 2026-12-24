// Package check is `monitor check`: it prints each project and what the Monitor would read for it, names every mistake in the settings
// and writes nothing. A secret's value is never printed: a secrets file is only parsed, and a refusal names a file and a line.
package check

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/broker"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// Run checks the settings file at path, prints what it finds to out and each mistake to errs, and returns how many mistakes there are.
func Run(out, errs io.Writer, path string, env settings.Env) int {
	s, err := settings.Load(path, env)
	if err != nil {
		fmt.Fprintln(errs, "mistake:", err)
		return 1
	}
	fmt.Fprintf(out, "settings: %s\n", s.Path)
	var mistakes []string
	facts := make([]*project.Facts, len(s.Projects))
	for i, p := range s.Projects {
		mistakes = append(mistakes, checkProject(out, p, &facts[i])...)
	}
	mistakes = append(mistakes, twice(s.Projects)...)
	mistakes = append(mistakes, overlaps(s.Projects, facts)...)
	mistakes = append(mistakes, general(out, s)...)
	for _, m := range mistakes {
		fmt.Fprintln(errs, "mistake:", m)
	}
	if len(mistakes) > 0 {
		fmt.Fprintf(errs, "%d mistake(s) in %s\n", len(mistakes), s.Path)
	}
	return len(mistakes)
}

// checkProject prints one project and what is read for it. facts is left nil when its checkout cannot be read.
func checkProject(out io.Writer, p settings.Project, facts **project.Facts) []string {
	landing := *p.Landing
	fmt.Fprintf(out, "project %s (%s)\n  checkout: %s\n  landing: %s\n  identity: %s\n", p.Name, p.Repository, p.Checkout, yesNo(landing), identityWords(p.Identity))
	if info, err := os.Stat(p.Checkout); err != nil || !info.IsDir() {
		fmt.Fprintln(out, "  not read: the checkout is missing")
		return []string{fmt.Sprintf("project %s: the checkout %s is not a folder", p.Name, p.Checkout)}
	}
	f, err := project.Read(p.Checkout, landing)
	if err != nil {
		fmt.Fprintln(out, "  not read: see the mistake")
		return []string{fmt.Sprintf("project %s: %v", p.Name, err)}
	}
	*facts = &f
	fmt.Fprintf(out, "  reads: target branch %s\n", f.Target)
	fmt.Fprintf(out, "  reads: bots %s\n", botWords(f))
	fmt.Fprintf(out, "  reads: review marker %s\n", orNone(f.ReviewMarker))
	if len(f.Pods) == 0 {
		fmt.Fprintln(out, "  reads: no pods")
	}
	for _, pod := range f.Pods {
		fmt.Fprintf(out, "  reads: %s pods begin %s\n", pod.Kind, pod.Begin)
	}
	return nil
}

func botWords(f project.Facts) string {
	return fmt.Sprintf("sessions %s, landing %s", orNone(f.DevBot), orNone(f.LandingBot))
}

// listedTwice says why two projects are one, "" when they are not: the same name, the same repository (GitHub ignores case) or the
// same checkout folder.
func listedTwice(a, b settings.Project) string {
	switch {
	case a.Name == b.Name:
		return fmt.Sprintf("project %s is listed twice", a.Name)
	case strings.EqualFold(a.Repository, b.Repository):
		return fmt.Sprintf("projects %s and %s are both repository %s", b.Name, a.Name, a.Repository)
	case sameFolder(a.Checkout, b.Checkout):
		return fmt.Sprintf("projects %s and %s are both checkout %s", b.Name, a.Name, a.Checkout)
	}
	return ""
}

// twice names each project listed twice.
func twice(projects []settings.Project) []string {
	var found []string
	for i, a := range projects {
		for _, b := range projects[:i] {
			if why := listedTwice(a, b); why != "" {
				found = append(found, why)
			}
		}
	}
	return found
}

func sameFolder(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// overlaps names two projects whose pod name beginnings overlap (one begins with the other), with each pair of beginnings: a machine
// of one would be taken for the other's. A project's own beginnings are held apart by its own settings, and a project listed twice is
// named by twice alone.
func overlaps(projects []settings.Project, facts []*project.Facts) []string {
	var found []string
	for i, a := range facts {
		for j, b := range facts[:i] {
			if a == nil || b == nil || listedTwice(projects[i], projects[j]) != "" {
				continue
			}
			var pairs []string
			for _, pa := range a.Pods {
				for _, pb := range b.Pods {
					if strings.HasPrefix(pa.Begin, pb.Begin) || strings.HasPrefix(pb.Begin, pa.Begin) {
						pairs = append(pairs, fmt.Sprintf("%s pods begin %s and %s pods begin %s", pb.Kind, pb.Begin, pa.Kind, pa.Begin))
					}
				}
			}
			if len(pairs) > 0 {
				found = append(found, fmt.Sprintf("projects %s and %s have pod names that begin one another: %s", projects[j].Name, projects[i].Name, strings.Join(pairs, "; ")))
			}
		}
	}
	return found
}

// general prints the computer's own settings and reads what they name, without printing a value.
func general(out io.Writer, s settings.Settings) []string {
	var mistakes []string
	fmt.Fprintf(out, "login folder: %s%s\n", orNone(s.LoginFolder), isDefault(s.Default.LoginFolder))
	fmt.Fprintf(out, "secrets files: %s%s\n", orNone(strings.Join(s.SecretsFiles, ", ")), isDefault(s.Default.SecretsFiles))
	for _, file := range s.SecretsFiles {
		if _, err := os.Stat(file); err != nil {
			fmt.Fprintf(out, "  %s is not there: it adds no keys\n", file)
			continue
		}
		if _, err := secretfile.Load([]string{file}); err != nil {
			mistakes = append(mistakes, err.Error())
		}
	}
	where := s.BrokerLoginFolder + isDefault(s.Default.BrokerLoginFolder)
	if s.BrokerLoginFolder == "" {
		fmt.Fprintln(out, "broker login folder: none")
	} else if _, err := broker.Read(s.BrokerLoginFolder); err != nil {
		fmt.Fprintf(out, "broker login folder: %s (%v)\n", where, err)
	} else {
		fmt.Fprintf(out, "broker login folder: %s (a login and the broker's address are there)\n", where)
	}
	if l := s.DailyLimits; l != nil {
		fmt.Fprintf(out, "daily limits: spend %s, models %s\n", dollars(l.Spend), dollars(l.Model))
	} else {
		fmt.Fprintln(out, "daily limits: none")
	}
	fmt.Fprintf(out, "droplet: %s\n", orNone(s.Droplet))
	return mistakes
}

// isDefault marks a path the Factory chose because the settings left the key out.
func isDefault(is bool) string {
	if is {
		return " (default)"
	}
	return ""
}

func dollars(v float64) string {
	if v == 0 {
		return "not set"
	}
	return fmt.Sprintf("$%.2f", v)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func identityWords(identity string) string {
	if identity == "" {
		return "none (commands run with the Monitor's own environment)"
	}
	return identity
}
