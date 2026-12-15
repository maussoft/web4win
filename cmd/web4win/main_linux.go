// Command web4win is a small web browser.
package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/maussoft/web4win/internal/diag"
	"github.com/maussoft/web4win/internal/gtkui"
	"github.com/maussoft/web4win/internal/update"
)

// version is set at build time (-ldflags -X main.version=...).
var version = "dev"

func main() {
	runtime.LockOSThread() // GTK has to stay on one thread
	diag.Start("web4win", version, update.Verify)
	defer func() {
		if r := recover(); r != nil {
			diag.Crash(r, debug.Stack())
			fmt.Fprintf(os.Stderr, "web4win crashed: %v\n\n%s", r, debug.Stack())
			os.Exit(2)
		}
	}()
	diag.Exit(gtkui.Run(version, strings.Join(os.Args[1:], " ")))
}
