// podimage is what the pod image's workflow asks in Go: a target's tag, the build context its tag is the hash of, whether the
// registry already holds it, whether any layer of a built image holds what must not be published, whether a change
// reaches the workflow at all, and the review commands the workflow runs in the image. The image itself is images/pod.
//
//	go run ./internal/podimage ref -target base|factory      the image's name and tag
//	go run ./internal/podimage context -target T -dir DIR    write the build context, with its build-args file, into DIR
//	go run ./internal/podimage registry -ref REF             "push" or "skip"; fails on an unclear answer
//	go run ./internal/podimage size -ref REF                 the image's compressed size in the registry
//	docker save REF | go run ./internal/podimage layers      fails when a layer holds what must not be published
//	go run ./internal/podimage needed CHANGED                "yes" or "no" for a NUL-separated list of changed paths
//	go run ./internal/podimage review -dir DIR               write review.toml's commands into DIR, one file each
//
// registry and size sign in with GHCR_TOKEN and GITHUB_ACTOR.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
)

// Image is where the images are pushed: the base as <hash>, the Factory's form as factory-<hash>.
const Image = "ghcr.io/efi0ng/fomo-pod"

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if err := command(args, stdin, stdout); err != nil {
		fmt.Fprintln(stderr, "podimage:", err)
		return 1
	}
	return 0
}

func command(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("say ref, context, registry, size, layers, needed or review")
	}
	verb := args[0]
	flags := flag.NewFlagSet(verb, flag.ContinueOnError)
	target := flags.String("target", "", "base or factory")
	dir := flags.String("dir", "", "the folder the context or the commands are written into")
	ref := flags.String("ref", "", "the image and tag")
	root := flags.String("root", ".", "the repository root")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	switch verb {
	case "ref", "context":
		tools, err := pins.Image()
		if err != nil {
			return err
		}
		c, err := Context(os.DirFS(*root), tools, *target)
		if err != nil {
			return err
		}
		if verb == "ref" {
			fmt.Fprintf(stdout, "%s:%s\n", Image, c.Tag())
			return nil
		}
		return c.Write(*dir)
	case "registry", "size":
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		r := Registry{Base: "https://ghcr.io", User: os.Getenv("GITHUB_ACTOR"), Token: os.Getenv("GHCR_TOKEN"), Client: http.DefaultClient}
		repo, tag, ok := strings.Cut(strings.TrimPrefix(*ref, "ghcr.io/"), ":")
		if !ok {
			return fmt.Errorf("-ref %q is not ghcr.io/<owner>/<name>:<tag>", *ref)
		}
		if verb == "size" {
			n, err := r.Size(ctx, repo, tag)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "size: %s is %d bytes compressed (%.0f MB)\n", *ref, n, float64(n)/1e6)
			return nil
		}
		choice, err := r.Choose(ctx, repo, tag)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, choice)
		return nil
	case "layers":
		found, err := CheckImage(stdin)
		if err != nil {
			return err
		}
		if len(found) > 0 {
			return fmt.Errorf("the image must not be published, %d entries, among them:\n  %s", len(found), strings.Join(found[:min(len(found), 20)], "\n  "))
		}
		fmt.Fprintln(stdout, "layers: no Claude Code, ssh host key or npm cache")
		return nil
	case "needed":
		list, err := os.ReadFile(flags.Arg(0))
		if err != nil {
			return err
		}
		if Needed(strings.Split(string(list), "\x00")) {
			fmt.Fprintln(stdout, "yes")
		} else {
			fmt.Fprintln(stdout, "no")
		}
		return nil
	case "review":
		return writeReview(filepath.Join(*root, reviewFile), *dir)
	}
	return fmt.Errorf("unknown command %q", verb)
}
