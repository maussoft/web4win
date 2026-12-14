// Command web4win is a web browser for Windows without JavaScript. It is
// meant first of all to get another browser onto a fresh machine.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/maussoft/web4win/internal/diag"
	"github.com/maussoft/web4win/internal/ui"
	wui "github.com/rodrigocfd/windigo/ui"
)

// version is set at build time (-ldflags -X main.version=...).
var version = "dev"

func main() {
	runtime.LockOSThread() // the Win32 GUI is single-threaded

	// A GUI program has no console: fatal errors and panics in other
	// goroutines are written to a log file instead.
	if dir, err := os.UserCacheDir(); err == nil {
		dir = filepath.Join(dir, "web4win")
		if os.MkdirAll(dir, 0o755) == nil {
			if f, err := os.Create(filepath.Join(dir, "crash.log")); err == nil {
				debug.SetCrashOutput(f, debug.CrashOptions{})
				f.Close()
			}
		}
	}

	diag.Start("web4win", version) // after that: it takes over when bugs4win asks

	defer func() {
		if r := recover(); r != nil {
			diag.Crash(r, debug.Stack())
			wui.MsgError(nil, "web4win", "web4win crashed", fmt.Sprintf("%v\n\n%s", r, debug.Stack()))
			os.Exit(2)
		}
	}()

	diag.Exit(ui.Run(version, strings.Join(os.Args[1:], " ")))
}
