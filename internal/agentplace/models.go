// Package agentplace writes the orchestrator models factory.toml names into the work user's own harness settings
// (fomo-agents install --project --user-settings). It never writes in the project: its root is only read, for the model
// its own settings choose.
package agentplace

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentsettings"
)

// SetModels writes each harness's orchestrator model (cfg's [agents.<harness>] model) into the work user's own settings
// file, merged: other keys stay, a file that is not valid JSON is left as it is and its error is returned after the
// other harnesses are done. Only the model key is written, and nothing is recorded, so a model a later config drops
// stays as set. A model the file already holds is not written again. The returned notes name what was written and any
// model the project's own settings choose, which wins; project is only read.
func SetModels(d Dirs, cfg agentconf.Config, project string) ([]string, error) {
	var notes []string
	var errs []error
	for _, h := range d.harnesses() {
		model := cfg.Harness[h.name].Model
		if model == "" {
			continue
		}
		file := filepath.Join(h.root, h.settingsFile)
		cur, err := agentsettings.Read(file, h.modelKey)
		if err == nil && cur != model {
			err = agentsettings.Merge(file, agentsettings.Change{ModelKey: h.modelKey, Model: model, Schema: h.schema})
			if err == nil {
				notes = append(notes, fmt.Sprintf("%s: set the default model %s in %s", h.name, model, file))
			}
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if m := projectModel(project, h); m != "" {
			notes = append(notes, fmt.Sprintf("%s: the project's own settings set model %s; the project's wins over the model set for the work user", h.name, m))
		}
	}
	return notes, errors.Join(errs...)
}

// projectModel is the model the project's own settings choose for h, read only; a file that does not parse is no answer.
func projectModel(project string, h harness) string {
	for _, f := range h.projectConfig {
		if m, err := agentsettings.Read(filepath.Join(project, f), h.modelKey); err == nil && m != "" {
			return m
		}
	}
	return ""
}
