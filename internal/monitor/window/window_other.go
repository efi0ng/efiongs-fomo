//go:build !windows && !(darwin && cgo)

package window

import (
	"fmt"
	"os"
)

// Available is whether this build has a window: WebView2 on Windows, WebKit on a Mac built with cgo. Linux has none (the pods only build
// and test the code), and a Mac build without cgo has none either.
const Available = false

// Run has nothing to show here.
func Run(Options) error { return ErrNoWindow }

// Alert says it on the error output.
func Alert(title, text string) { fmt.Fprintln(os.Stderr, title+": "+text) }
