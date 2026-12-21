//go:build windows

package window

import (
	"fmt"
	"os"
	"testing"
)

func TestOnlyOneCopyHoldsTheMutex(t *testing.T) {
	name := fmt.Sprintf(`Local\EfiongsFomoMonitorTest%d`, os.Getpid())
	first, release, err := claim(name)
	if err != nil || !first {
		t.Fatalf("the first claim: first=%v err=%v", first, err)
	}
	second, releaseSecond, err := claim(name)
	if err != nil || second {
		t.Errorf("a second claim while the first is held: first=%v err=%v, want not first", second, err)
	}
	releaseSecond()
	release()
	again, releaseAgain, err := claim(name)
	defer releaseAgain()
	if err != nil || !again {
		t.Errorf("a claim after the release: first=%v err=%v, want first", again, err)
	}
}
