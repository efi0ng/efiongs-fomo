// Package pmcheck is the PM's check: one read-only reading of the sessions, the Needs you list, the dev pods, the
// default branches, the open pull requests and the Linear lists of the products the PM watches, printed as the few
// lines the PM acts on. A part that cannot be read says FAILED and why, and the others still print.
package pmcheck

import (
	"context"
	"strings"
	"sync"
	"time"
)

// Deps are what the check reads through. Tests stand in for every one.
type Deps struct {
	Run  Runner
	Env  []string // os.Environ's form
	Home string
	Now  func() time.Time
}

// Part is a heading and its lines. A part with no lines is not printed; one with no heading prints its lines alone.
type Part struct {
	Heading string
	Lines   []string
}

type checker struct {
	Deps
	set      Settings
	products []Product
}

// task reads some parts; the parts it returns keep their order.
type task func(ctx context.Context) []Part

// Check reads everything the settings name and returns the text to print. The error is a *SettingsError, and then
// nothing was read.
func Check(ctx context.Context, d Deps) (string, error) {
	set, err := LoadSettings(d.Home)
	if err != nil {
		return "", err
	}
	c := &checker{Deps: d, set: set, products: readProducts(ctx, d.Run, set.Products)}
	tasks := []task{c.sessions, c.needsYou, c.pods, c.commits, c.pullRequests, c.issues, c.pageSizes}
	results := make([][]Part, len(tasks))
	var wg sync.WaitGroup
	for i, t := range tasks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = t(ctx)
		}()
	}
	wg.Wait()
	var parts []Part
	for _, r := range results {
		parts = append(parts, r...)
	}
	return render(parts), nil
}

func readProducts(ctx context.Context, run Runner, dirs []string) []Product {
	products := make([]Product, len(dirs))
	var wg sync.WaitGroup
	for i, dir := range dirs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			products[i] = readProduct(ctx, run, dir)
		}()
	}
	wg.Wait()
	return products
}

// render is every part that has lines, in order, one line each; nothing at all reads `nothing to report`.
func render(parts []Part) string {
	var lines []string
	for _, p := range parts {
		if len(p.Lines) == 0 {
			continue
		}
		if p.Heading != "" {
			lines = append(lines, "== "+oneLine(p.Heading))
		}
		for _, l := range p.Lines {
			lines = append(lines, oneLine(l))
		}
	}
	if len(lines) == 0 {
		return "nothing to report\n"
	}
	return strings.Join(lines, "\n") + "\n"
}

// oneLine folds every run of whitespace, newlines included, into one space: text from outside (a title, a reason)
// must not break the one-line-per-fact output.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// fail is a part that could not be read.
func fail(heading, reason string) Part {
	return Part{Heading: heading, Lines: []string{failed(reason)}}
}

// readable are the products whose folder and factory.toml were read.
func (c *checker) readable() []Product {
	var out []Product
	for _, p := range c.products {
		if p.Err == "" {
			out = append(out, p)
		}
	}
	return out
}
