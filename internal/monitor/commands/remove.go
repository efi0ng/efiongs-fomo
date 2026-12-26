package commands

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// removeTimeout bounds one removal; a provider's own calls have their own limit.
const removeTimeout = 8 * time.Minute

// Remove is the hidden removal command: it reads the settings, looks the machine up again at the provider, and removes it only when its
// name begins as a listed project's pods or the box file's pool's do. It says what it did and returns the exit code (0 only when the machine was removed).
func Remove(out io.Writer, path string, env settings.Env, provider, id string) int {
	s, err := settings.Load(path, env)
	if err != nil {
		fmt.Fprintln(out, "The settings can't be read:", err)
		return 1
	}
	facts := map[string]project.Facts{}
	for _, p := range s.Projects {
		if f, err := project.Read(p.Checkout, *p.Landing); err == nil { // a project that cannot be read lists no pods: its machines are refused
			facts[p.Name] = f
		}
	}
	central, err := project.Central()
	if err != nil { // its pool's pods are then not known as the Factory's, and are refused
		fmt.Fprintln(out, "The box file is not read:", err)
	}
	deps := sources.ProviderDeps{HTTP: &http.Client{Timeout: time.Minute}, Secrets: sources.SecretsFrom(s.SecretsFiles), Now: time.Now, Pods: sources.PodNamesOf(facts).With(central)}
	ctx, cancel := context.WithTimeout(context.Background(), removeTimeout)
	defer cancel()
	text, removed, err := sources.RemoveMachine(ctx, deps, provider, id)
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	fmt.Fprintln(out, text)
	if !removed {
		return 1
	}
	return 0
}
