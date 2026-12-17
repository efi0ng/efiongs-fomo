package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"

	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// sweep removes every pod with the pool's prefix, or the landing prefix, through the providers: the way to end the pool's pods when the
// service is not there to do it.
func sweep(args []string, out, errs io.Writer) error {
	_, config, err := flagsFor("sweep", args, errs, func(*flag.FlagSet) {})
	if err != nil {
		return err
	}
	cfg, err := pool.LoadConfig(*config)
	if err != nil {
		return err
	}
	provs, err := buildProviders(cfg, false, slog.New(slog.NewTextHandler(errs, nil)))
	if err != nil {
		return err
	}
	prefixes := []string{cfg.Prefix}
	if cfg.Landing != nil {
		prefixes = append(prefixes, cfg.Landing.NamePrefix)
	}
	var failed []error
	for _, prefix := range prefixes {
		removed, err := pool.RemoveOurs(context.Background(), provs, prefix)
		for _, name := range removed {
			fmt.Fprintf(out, "removed %s\n", name)
		}
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}
