package main

import (
	"context"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// The landing tells "no such object" from a failed read by what this program prints, so the two are tested together.
func TestTheLandingTellsAMissingObjectFromAFailedRead(t *testing.T) {
	f := newFakeS3(t)
	f.seed("ci-logs/p/there.json", "{}")
	flags := f.project(t)
	store := landing.Cistore{Program: "cistore", Config: flags[1], Secrets: []string{flags[3]}, Run: func(_ context.Context, c landing.Command) landing.Result {
		code, out, errs := run(t, nil, c.Argv[1:]...)
		return landing.Result{Code: code, Stdout: out, Stderr: errs}
	}}
	get := func(key string) (string, bool, error) { return store.Get(context.Background(), key) }

	if text, ok, err := get("p/there.json"); text != "{}" || !ok || err != nil {
		t.Errorf("an object that is there: %q %v %v", text, ok, err)
	}
	if _, ok, err := get("p/none.json"); ok || err != nil {
		t.Errorf("an object that is not there: ok %v err %v, want no object and no error", ok, err)
	}
	f.missing = "NoSuchBucket"
	if _, _, err := get("p/none.json"); err == nil {
		t.Error("a bucket that is not there counts as a missing object")
	}
	f.deny = true
	if _, _, err := get("p/none.json"); err == nil {
		t.Error("a refused read counts as a missing object")
	}
	f.Close()
	if _, _, err := get("p/none.json"); err == nil {
		t.Error("a store that does not answer counts as a missing object")
	}
}
