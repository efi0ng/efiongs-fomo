package queue

import (
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

// LoadCaretakerFacts reads what the map caretaker alone needs of the factory.toml of folder: the target branch from
// [plan] base, and from [daemon] the owner and the [[daemon.caretaker]] entry. A repository with no landing queue has
// no [landing] table and no more of [daemon] than this; an unknown key is still refused. Audit is nil with no entry.
func LoadCaretakerFacts(folder string) (Facts, error) {
	plan, err := planconf.Load(folder)
	if err != nil {
		return Facts{}, err
	}
	daemon, md, file, err := decodeDaemon(folder)
	if err != nil {
		return Facts{}, err
	}
	if !md.IsDefined("daemon", "owner") {
		return Facts{}, fmt.Errorf("%s: [daemon] owner is missing", file)
	}
	if strings.TrimSpace(daemon.Owner) == "" {
		return Facts{}, fmt.Errorf("%s: [daemon] owner is empty", file)
	}
	if err := checkCaretakers(file, folder, md, daemon.Caretaker); err != nil {
		return Facts{}, err
	}
	return Facts{Target: plan.Base, Owner: daemon.Owner, Audit: daemon.audit()}, nil
}
