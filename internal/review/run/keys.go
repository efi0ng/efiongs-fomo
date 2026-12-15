package run

import "sync"

// keySet is every secret the run has held, for the scrub: the model login's token changes before each pass, so the set grows.
type keySet struct {
	mu   sync.Mutex
	list []string
}

func (k *keySet) add(secret string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.list = append(k.list, secret)
}

func (k *keySet) all() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.list...)
}
