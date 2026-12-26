package main

import (
	"flag"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// settingsSource is where a command's settings come from: a central Droplet's box file or a product's factory.toml.
type settingsSource struct{ box, config *string }

func sourceFlags(flags *flag.FlagSet) settingsSource {
	return settingsSource{
		box:    flags.String("box", "", "a central Droplet's box file (default: the one this computer's ci-box file names)"),
		config: flags.String("config", "", "a product's factory.toml, whatever box file this computer names (default: the nearest above the working folder)"),
	}
}

func (s settingsSource) open() (*cibox.Box, error) {
	if *s.box != "" && *s.config != "" {
		return nil, usageError("--box and --config name two different boxes: give one")
	}
	return cibox.Open(*s.box, *s.config, ".")
}
