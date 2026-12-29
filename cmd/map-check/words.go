package main

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

const wordsUsage = "usage: map-check words [--root DIR] [--limit N] PATH..."

// defaultWordLimit is above the largest card the limit was set against: cards are pruned, never split only to meet a number.
const defaultWordLimit = 6000

// words is `map-check words`: `<path> <words> <limit>` for each card, counting the words after the front matter. A card
// over the limit is an answer like any other; only a path it cannot read is a failure.
func words(args []string, out, errs io.Writer) (int, error) {
	flags := flag.NewFlagSet("words", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	root := flags.String("root", ".", "repository root")
	limit := flags.Int("limit", defaultWordLimit, "the most body words a card may have")
	if err := flags.Parse(args); err != nil {
		return 0, fmt.Errorf("words: %v\n%s", err, wordsUsage)
	}
	if flags.NArg() == 0 || *limit < 1 {
		return 0, fmt.Errorf("words needs a PATH and a limit above 0\n%s", wordsUsage)
	}
	code := 0
	for _, path := range flags.Args() {
		full := path
		if !filepath.IsAbs(full) {
			full = filepath.Join(*root, path)
		}
		text, err := readText(full)
		if err != nil {
			fmt.Fprintf(errs, "map-check: %s cannot be read: %v\n", path, err)
			code = 1
			continue
		}
		if front := frontRe.FindStringIndex(text); front != nil {
			text = text[front[1]:]
		}
		fmt.Fprintf(out, "%s %d %d\n", path, len(strings.Fields(text)), *limit)
	}
	return code, nil
}
