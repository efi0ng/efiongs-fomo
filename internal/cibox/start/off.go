package start

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
)

// A part of a live box that lacks its setting does not stop a start: the box is built without it. So the start says which,
// before it creates anything, and `start --check` says the same and changes nothing.

// off are the lines that name each part a start from here would leave out, and the setting it lacks: the parts of a
// live box, which a plain trial is given none of, then the other names of the secrets list this box gets.
func (r *run) off() []string {
	box := r.d.Box
	o := &offLines{get: r.d.Values.Get, named: map[string]bool{}}
	if r.keyed() {
		o.parts(box)
		o.secrets(box, box.Secrets.Box, box.Secrets.Required)
	} else {
		o.secrets(box, box.Secrets.Trial, box.Secrets.TrialRequired)
	}
	return o.lines
}

// offLines gathers the lines; named are the settings a line has already named.
type offLines struct {
	get   func(name string) string
	lines []string
	named map[string]bool
}

func (o *offLines) add(line string) {
	if !slices.Contains(o.lines, line) {
		o.lines = append(o.lines, line)
	}
}

func (o *offLines) off(part, setting, lacks string) {
	o.named[setting] = true
	o.add(fmt.Sprintf("%s will be off: %s", part, lacks))
}

func (o *offLines) unset(part, setting string) bool {
	if setting == "" || o.get(setting) != "" {
		return false
	}
	o.off(part, setting, setting+" is not set")
	return true
}

func (o *offLines) keyFile(part, setting string) {
	if o.unset(part, setting) || setting == "" {
		return
	}
	if file := o.get(setting); !isFile(file) {
		o.off(part, setting, fmt.Sprintf("%s names %s, which is missing", setting, file))
	}
}

func (o *offLines) parts(box *cibox.Box) {
	if p := box.Pages; p != nil {
		o.keyFile("the pages", p.KeyFileSecret)
		if !o.unset("reading the pages", p.ReaderSetting) && !cibox.ValidReader(o.get(p.ReaderSetting)) {
			o.off("reading the pages", p.ReaderSetting, p.ReaderSetting+" is not a sign-in name")
		}
	}
	for _, c := range box.Caretakers() {
		o.unset("the map caretaker", c.ClientIDSecret)
		o.keyFile("the map caretaker", c.KeyFileSecret)
		o.unset("the map caretaker's paid model key", c.ModelKeySecret)
	}
	o.unset("the reviews' paid model key", box.Central.Review.ModelKeySecret)
	for _, repo := range box.Central.Review.Repos {
		o.unset("the paid model key of "+strings.ToLower(repo.Name)+"'s reviews", repo.ModelKeySecret)
	}
}

// secrets names each unset name of the list that a start goes on without and no line has named, with what it serves
// where that is known.
func (o *offLines) secrets(box *cibox.Box, list, required []string) {
	var providers []string
	if text, err := box.PoolTemplate(); err == nil {
		providers, _ = poolfile.ProviderKeys(text) // a template that cannot be read refuses the start on its own
	}
	for _, name := range list {
		if o.named[name] || slices.Contains(required, name) || o.get(name) != "" {
			continue
		}
		switch {
		case slices.Contains(providers, name):
			o.add(fmt.Sprintf("the pool will not start: %s is not set", name))
		case slices.Contains(box.Secrets.Bucket, name):
			o.off("the log store's record", name, name+" is not set")
		case slices.Contains(box.Secrets.PodOAuth, name):
			o.off("job tokens for the pods", name, name+" is not set")
		default:
			o.add(name + " is not set: the box goes without it")
		}
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (r *run) sayOff() {
	for _, line := range r.off() {
		r.say("%s", line)
	}
}

// standing is why no box of the name can be created now: a Droplet of it exists, or, for the central Droplet, a machine
// on the tailnet still holds the name every client finds it by.
func (r *run) standing(ctx context.Context) (string, error) {
	droplets, err := r.d.Cloud.Droplets(ctx, r.o.Name)
	if err != nil {
		return "", err
	}
	if len(droplets) > 0 {
		names := make([]string, len(droplets))
		for i, x := range droplets {
			names[i] = x.Name
		}
		return fmt.Sprintf("A box already exists (%s); run `status`, or `stop` it first.", strings.Join(names, ", ")), nil
	}
	if r.d.Box.Central == nil {
		return "", nil
	}
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return fmt.Sprintf("cannot tell whether a machine on the tailnet still holds the name %s: %v", r.o.Name, err), nil
	}
	if _, held := st.Holder(r.o.Name); held {
		return fmt.Sprintf("a machine on the tailnet still holds the name %[1]s, so a new box would be given %[1]s-1 and no client would find it: delete %[1]s in Tailscale's console (Machines), then start again", r.o.Name), nil
	}
	return "", nil
}

// check is the end of `start --check`: what would be off, then what would refuse a start now, if anything.
func (r *run) check(ctx context.Context, why string) error {
	r.sayOff()
	if why == "" {
		var err error
		if why, err = r.standing(ctx); err != nil {
			return err
		}
	}
	if why != "" {
		return r.refused(why)
	}
	r.say("a start would go on; nothing was changed")
	return nil
}
