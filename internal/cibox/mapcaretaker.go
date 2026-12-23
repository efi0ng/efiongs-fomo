package cibox

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

func (s Settings) isKind(job, kind string) bool {
	for _, j := range s.Jobs {
		if j.Name == job {
			return j.Kind == kind
		}
	}
	return false
}

// validateMapCaretaker holds the `[map_caretaker]` table and the job of kind map-caretaker to each other, and the table's names to the lists the box is given
// from: a secret the box is never sent, or a setting it never holds, would leave the audit refused at every run.
func (s Settings) validateMapCaretaker(hasJob bool) error {
	m := s.MapCaretaker
	switch {
	case m == nil && !hasJob:
		return nil
	case m == nil:
		return fmt.Errorf("a job of kind %s needs the [map_caretaker] table", JobMapCaretaker)
	case !hasJob:
		return fmt.Errorf("[map_caretaker] is for a job of kind %s, and there is none", JobMapCaretaker)
	case s.Secrets.CaretakerKeyFile == "":
		return fmt.Errorf("a job of kind %s needs secrets.caretaker_key_file, the App's key file", JobMapCaretaker)
	}
	for _, name := range []string{m.Settings, m.Session} {
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return fmt.Errorf("map_caretaker: %q must be a path inside the project", name)
		}
	}
	for _, n := range []struct{ key, name string }{{"client_id_secret", m.ClientIDSecret}, {"model_key_secret", m.ModelKeySecret}} {
		if n.name != "" && !slices.Contains(s.Secrets.Box, n.name) {
			return fmt.Errorf("map_caretaker.%s %q is not in secrets.box: the box would never be sent it", n.key, n.name)
		}
	}
	for _, n := range []struct{ key, name string }{{"pod_cap_setting", m.PodCapSetting}, {"model_cap_setting", m.ModelCapSetting}} {
		if n.name != "" && !slices.Contains(s.Names.Box, n.name) {
			return fmt.Errorf("map_caretaker.%s %q is not in settings.box: the box would never hold it", n.key, n.name)
		}
	}
	return nil
}

// checkAuditBound refuses a time limit of the audit's job that is shorter than the session settings allow one run to take (the wait for a pod, each
// stage and the after command), read from the project's own folder: the job service would kill a run that had paid for its pod.
func (s Settings) checkAuditBound(root string) error {
	if s.MapCaretaker == nil {
		return nil
	}
	file := filepath.Join(root, filepath.FromSlash(s.MapCaretaker.Session))
	cfg, err := config.LoadSession(file)
	if err != nil {
		return err
	}
	bound := mapcaretaker.SessionBound(cfg)
	for _, j := range s.Jobs {
		if j.Kind == JobMapCaretaker && time.Duration(j.TimeLimitSeconds)*time.Second < bound {
			return fmt.Errorf("job %q: time_limit_seconds %d is less than the %d the session settings %s allow (the wait for a pod, each stage and the after command)",
				j.Name, j.TimeLimitSeconds, int(bound.Seconds()), s.MapCaretaker.Session)
		}
	}
	return nil
}
