package setup

import (
	"errors"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
)

// What a running central Droplet does with a new list of computers, for `ci-box box push`, in one process under the push
// lock: it asks that nothing runs, holds the landing daemon back, gives the broker and the pool the list's keys, restarts
// them, and starts the daemon again. A list that is not in effect with a running daemon at the end is taken back.
// Nothing here says or returns a line of the broker's config, which holds every password.

// Sent is a list as a push sent it: its text, its digest there, and the digest of the list the push read on this box.
type Sent struct {
	Text     []byte
	Sum, Had string
}

// computersCopy is the list the box has; a box that was given none has none.
func computersCopy(h Host) (computers.List, error) {
	text, found, err := read(h, cibox.ComputersCopy)
	if err != nil || !found {
		return nil, err
	}
	return computers.Parse(text)
}

// taken checks that the list arrived whole, names a computer and is meant to replace what the box has.
func taken(h Host, sent Sent) (computers.List, error) {
	if cibox.Digest(sent.Text) != sent.Sum {
		return nil, errors.New("the list did not arrive whole: it was not taken")
	}
	list, err := computers.Parse(sent.Text)
	if err != nil {
		return nil, fmt.Errorf("the list of computers was not taken: %w", err)
	}
	if len(list) == 0 {
		return nil, errors.New("the list names no computer: it was not taken, as it would lock every computer out")
	}
	have, _, err := read(h, cibox.ComputersCopy)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read; nothing was changed", cibox.ComputersCopy)
	}
	if cibox.Digest(have) != sent.Had {
		return nil, errors.New("the list on this box is no longer the one the push read: nothing was changed, push again")
	}
	return list, nil
}

// ApplyComputers makes the running box take the list sent, or leaves it as it was. It runs under cibox.PushLock.
func ApplyComputers(box *cibox.Box, h Host, sent Sent, pods PodLister) error {
	list, err := taken(h, sent)
	if err != nil {
		return err
	}
	if err := idle(box, h, pods); err != nil {
		return err
	}
	if err := holdDaemon(box, h); err != nil {
		return err
	}
	if err := idle(box, h, pods); err != nil { // one may have started before the hold
		return errors.Join(err, startDaemon(box, h))
	}
	change, err := applyList(box, h, list, sent.Text)
	if err != nil {
		return errors.Join(err, startDaemon(box, h))
	}
	if startDaemon(box, h) == nil {
		h.Say(fmt.Sprintf("the broker takes the keys of %s; %s restarted", strings.Join(list.Missing(nil), ", "), strings.Join(change.services, ", ")))
		return nil
	}
	// The daemon does not run with the new config: the old one is the one it ran with.
	if err := change.undo(box, h); err != nil {
		return errors.Join(fmt.Errorf("the landing daemon did not start with the new list, and %w", err), startDaemon(box, h))
	}
	old := fmt.Sprintf("the landing daemon did not start with the new list: the list was NOT taken, the old files are back and %s run",
		strings.Join(change.services, ", "))
	if err := startDaemon(box, h); err != nil {
		return fmt.Errorf("%s, but %w", old, err)
	}
	return errors.New(old + ", and the landing daemon runs")
}
