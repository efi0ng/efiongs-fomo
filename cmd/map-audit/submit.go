package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/mapaudit"
)

// submit is the review session's after command: it commits what the passes finished and publishes it. A trial commits
// locally and writes its text and diff to --out, and calls GitHub for nothing.
func submit(a args, s mapaudit.Settings, _ io.Reader, out io.Writer) (int, error) {
	if err := needCard(a, "submit"); err != nil {
		return 0, err
	}
	first, err := finalOf("REVIEW_FIRST_FINAL")
	if err != nil {
		return 0, err
	}
	second, err := finalOf("REVIEW_SECOND_FINAL")
	if err != nil {
		return 0, err
	}
	forge, err := forgeFor(a)
	if err != nil {
		return 0, err
	}
	base := a.base
	if base == "" {
		base = strings.TrimPrefix(os.Getenv("REVIEW_BASE"), "origin/")
	}
	if base == "" && !a.trial {
		return 0, errors.New("submit needs --base (or the review session's REVIEW_BASE)")
	}
	result, err := mapaudit.Submit(context.Background(), mapaudit.Options{
		Root: a.root, Settings: s, Card: a.card, FirstFinal: first, SecondFinal: second, SecondEnd: os.Getenv("REVIEW_SECOND_END"),
		StateFile: a.stateFile(), OutDir: a.outDir(), MapCheck: a.mapCheck, Base: base, Head: os.Getenv("REVIEW_HEAD"),
		Model: os.Getenv("REVIEW_MODEL"), Trial: a.trial, Forge: forge, Now: time.Now,
	})
	file := a.result
	if file == "" {
		file = filepath.Join(a.outDir(), "map-audit-result.json")
	}
	if writeErr := mapaudit.WriteResult(file, result); writeErr != nil && err == nil {
		err = writeErr
	}
	fmt.Fprintln(out, summary(result))
	switch {
	case err != nil, result.Status == mapaudit.StatusFailed:
		return 2, err
	case result.Status == mapaudit.StatusStopped:
		return 1, nil
	}
	return 0, nil
}

func summary(r mapaudit.Result) string {
	switch r.Status {
	case mapaudit.StatusPR:
		return fmt.Sprintf("map audit: PR #%d %s", r.PR, r.URL)
	case mapaudit.StatusTrial:
		return fmt.Sprintf("map audit: trial committed %.7s on %s; nothing pushed or opened", r.Head, r.Branch)
	}
	return fmt.Sprintf("map audit: %s (%s): %s", r.Status, r.Cause, r.Reason)
}

// forgeFor is the GitHub App's client, nil for a trial. The key is read from its file when GitHub is called, never here.
func forgeFor(a args) (mapaudit.Forge, error) {
	if a.trial {
		return nil, nil
	}
	if a.clientID == "" || a.keyFile == "" {
		return nil, errors.New("submit needs --client-id and --key-file (or --trial)")
	}
	repo := a.repo
	if repo == "" {
		var err error
		if repo, err = githubapp.OriginRepo(context.Background(), a.root); err != nil {
			return nil, fmt.Errorf("--repo: %w", err)
		}
	}
	return &githubapp.Client{ClientID: a.clientID, KeyFile: a.keyFile, Repo: repo, Permissions: githubapp.ContentsWrite}, nil
}
