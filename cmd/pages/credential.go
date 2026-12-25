package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/efi0ng/efiongs-fomo/internal/pages"
)

// runCredential is git's credential helper for a settings file that names none (hidden from the usage line: git runs
// it, with the repository and the settings folder in the command `pages` wrote). It answers "get" with a token for
// that repository alone and says nothing to "store" and "erase".
func runCredential(args []string, errs, out io.Writer, stdin io.Reader, env pages.Env) int {
	flags := flag.NewFlagSet("credential", flag.ContinueOnError)
	flags.SetOutput(errs)
	repo := flags.String("repo", "", "the pages repository (owner/name)")
	from := flags.String("settings-from", "", "the settings file's folder, which names the App")
	if err := flags.Parse(args); err != nil {
		return exitUsage
	}
	if *repo == "" || *from == "" {
		fmt.Fprintln(errs, "pages credential: --repo and --settings-from are needed")
		return exitUsage
	}
	reply, err := pages.Credential(context.Background(), flags.Arg(0), *repo, *from, stdin, env)
	if err != nil {
		fmt.Fprintln(errs, "pages credential:", err)
		return exitRequest
	}
	fmt.Fprint(out, reply)
	return 0
}
