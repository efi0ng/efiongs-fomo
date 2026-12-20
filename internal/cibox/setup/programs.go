package setup

import (
	"bytes"
	"fmt"
	"time"
)

const (
	programMode = 0o755
	// A required program is fetched this many times, this far apart, before the set-up fails.
	requiredTries = 3
	requiredWait  = 10 * time.Second
)

// installNats puts the pinned nats-server in place when the one there is another program; true when it did (the broker restarts). The
// installed program is compared by its sha-256 and never run: it is not run before it is known to be the pinned one.
func (r *run) installNats() (bool, error) {
	place := r.l.Program("nats-server")
	old, found, err := read(r.h, place)
	if err != nil {
		return false, err
	}
	if found && sum(old) == r.nats.MemberSHA256 {
		return false, nil
	}
	archive, err := r.fetch.Nats()
	if err != nil {
		return false, fmt.Errorf("the nats-server download failed: %w", err)
	}
	program, err := r.nats.Program(archive)
	if err != nil {
		return false, err
	}
	return true, r.h.Write(place, program, Spec{Mode: programMode})
}

// swapPool puts the pinned pod-pool in place when it differs: swapped is true when it did (the pool restarts), pinned that the program in place is the
// pinned one. A fetch or write that fails is said and the old program keeps running; with none in place it fails the set-up: a box without a pool is not set up.
func (r *run) swapPool() (swapped, pinned bool, err error) {
	place := r.l.Program(programPool)
	old, found, err := read(r.h, place)
	if err != nil {
		return false, false, err
	}
	new, err := r.fetch.Program(programPool)
	if err == nil && !(found && bytes.Equal(new, old)) {
		if err = r.h.Write(place, new, Spec{Mode: programMode}); err == nil {
			return true, true, nil
		}
	}
	switch {
	case err == nil:
		return false, true, nil
	case !found:
		return false, false, fmt.Errorf("the pinned pod-pool could not be installed and there is none (%v)", err)
	}
	r.h.Say(fmt.Sprintf("provision: the pinned pod-pool was not installed (%v); the pool keeps the old one", err))
	return false, false, nil
}

// swapOptional puts the pinned program in place when it differs; true when it did (its service restarts). Nothing here fails the set-up: a program
// that cannot be had is said and its service stays as it was, so a self-update is never blocked by it.
func (r *run) swapOptional(name, service string) (bool, error) {
	place := r.l.Program(name)
	old, found, err := read(r.h, place)
	if err != nil {
		return false, err
	}
	new, err := r.fetch.Program(name)
	if err == nil && found && bytes.Equal(new, old) {
		return false, nil
	}
	if err == nil {
		err = r.h.Write(place, new, Spec{Mode: programMode})
	}
	if err != nil {
		keeps := "does not run"
		if len(old) > 0 {
			keeps = "keeps the old one"
		}
		r.h.Say(fmt.Sprintf("provision: the pinned %s was not installed (%v); %s %s", name, err, service, keeps))
		return false, nil
	}
	return true, nil
}

// installRequired puts the pinned program in place of the installed one when it differs, and returns its bytes. Unlike the optional ones it fails the
// set-up when it cannot be had or written, an older one in place too: the box then stays on its release, and its job file, which names the program, is
// not written. The fetch is tried three times.
func (r *run) installRequired(name string) ([]byte, error) {
	place := r.l.Program(name)
	for try := 1; ; try++ {
		new, err := r.fetch.Program(name)
		if err == nil {
			var old []byte
			var found bool
			if old, found, err = read(r.h, place); err == nil && !(found && bytes.Equal(new, old)) {
				err = r.h.Write(place, new, Spec{Mode: programMode})
			}
			if err == nil {
				return new, nil
			}
		}
		if try == requiredTries {
			return nil, fmt.Errorf("the pinned %s could not be installed after %d tries (%v)", name, requiredTries, err)
		}
		r.h.Say(fmt.Sprintf("provision: the pinned %s was not installed (%v); trying again", name, err))
		r.h.Sleep(requiredWait)
	}
}

// putStartPath puts the pinned landing at the daemon's start path, a copy its user owns (the daemon's update replaces the file), when that file is
// missing or another release than the pin.
func (r *run) putStartPath(landing []byte) error {
	place := r.l.startPath()
	old, found, err := read(r.h, place)
	if err != nil {
		return err
	}
	if found && bytes.Equal(old, landing) {
		return nil
	}
	return r.h.Write(place, landing, Spec{Owner: r.l.ci(), Group: r.l.ci(), Mode: programMode})
}
