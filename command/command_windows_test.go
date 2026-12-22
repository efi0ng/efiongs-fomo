//go:build windows

package command

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// roleVar makes the test binary, run again, act as a parent or as the probe instead of testing.
const roleVar = "COMMAND_TEST_ROLE"

const (
	rolePlain   = "parent-plain"
	roleStarter = "parent-starter"
	roleGrouped = "parent-starter-grouped"
	roleProbe   = "probe"

	detachedProcess  = 0x00000008
	createNewConsole = 0x00000010
	newProcessGroup  = 0x00000200
)

func consoleWindow() uintptr {
	hwnd, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
	return hwnd
}

// consoleProcesses is how many processes share this process's console (0 with none).
func consoleProcesses() uintptr {
	var pids [16]uint32
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n
}

func TestMain(m *testing.M) {
	switch os.Getenv(roleVar) {
	case roleProbe:
		fmt.Print(consoleWindow(), " ", consoleProcesses())
		os.Exit(0)
	case rolePlain, roleStarter, roleGrouped:
		os.Setenv(roleVar, roleProbe)
		var cmd *exec.Cmd
		if os.Getenv("COMMAND_TEST_PARENT") == rolePlain {
			cmd = exec.Command(os.Args[0])
			// Hidden, so the control's console does not flash on the runner; the window still exists.
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		} else {
			cmd = New(os.Args[0])
			if os.Getenv("COMMAND_TEST_PARENT") == roleGrouped {
				cmd.SysProcAttr.CreationFlags |= newProcessGroup // what a caller that needs a group adds
			}
		}
		out, err := cmd.Output()
		if err != nil {
			fmt.Print("error: ", err)
			os.Exit(1)
		}
		fmt.Printf("%d %s", consoleWindow(), strings.TrimSpace(string(out)))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runParent runs this test binary again as a parent started with the given creation flags, which starts the probe the
// given way, and returns the parent's own console window, the probe's, and how many processes share the probe's console.
func runParent(t *testing.T, role string, flags uint32) (own, child, shared string) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), roleVar+"="+role, "COMMAND_TEST_PARENT="+role)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the parent did not run: %v, %s", err, out)
	}
	fields := strings.Fields(string(out))
	if len(fields) != 3 {
		t.Fatalf("unexpected parent output %q", out)
	}
	return fields[0], fields[1], fields[2]
}

// A program the starter starts from a parent with no console window gets none (the Monitor's flicker).
func TestAChildOfAParentWithoutAConsoleHasNoConsoleWindow(t *testing.T) {
	own, child, _ := runParent(t, roleStarter, detachedProcess)
	if own != "0" {
		t.Fatalf("the parent has a console window (%s); the test needs one with none", own)
	}
	if child != "0" {
		t.Fatalf("the child has a console window (%s); it must have none", child)
	}
}

// The control: without the starter the same parent's child gets a console window of its own, so the test above fails
// on code that does not hide it.
func TestWithoutTheStarterTheChildGetsAConsoleWindow(t *testing.T) {
	_, child, _ := runParent(t, rolePlain, detachedProcess)
	if child == "0" {
		t.Fatal("the child has no console window: the control proves nothing")
	}
}

// From a parent with a console the child shares it, so a terminal start keeps its output, input and Ctrl-C.
func TestAChildOfAParentWithAConsoleSharesIt(t *testing.T) {
	own, child, _ := runParent(t, roleStarter, createNewConsole)
	if own == "0" || child != own {
		t.Fatalf("the parent's console window is %s, the child's is %s; they must be the same, not 0", own, child)
	}
}

// A caller that adds flags (a process group) to the starter's keeps the hiding: a replaced flag would bring the flicker back.
func TestAddedFlagsKeepTheHiding(t *testing.T) {
	own, child, _ := runParent(t, roleGrouped, detachedProcess)
	if own != "0" {
		t.Fatalf("the parent has a console window (%s); the test needs one with none", own)
	}
	if child != "0" {
		t.Fatalf("the child has a console window (%s); added flags must not drop the hiding", child)
	}
}

// A parent with a console but no window (CREATE_NO_WINDOW, as on a CI runner) gives its child that console: a new one
// would take the parent's Ctrl-Break away from the child. The parent and the probe are the two processes on it.
func TestAChildOfAParentWithAWindowlessConsoleSharesIt(t *testing.T) {
	own, child, shared := runParent(t, roleStarter, createNoWindow)
	if own != "0" || child != "0" {
		t.Fatalf("console windows %s and %s; the windowless console must show none", own, child)
	}
	if shared != "2" {
		t.Fatalf("%s processes share the child's console; want 2 (the parent's console, not a new one)", shared)
	}
}
