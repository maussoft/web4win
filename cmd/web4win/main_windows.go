// Command web4win is a small web browser for Windows. It is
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
	"github.com/maussoft/web4win/internal/update"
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

	diag.Start("web4win", version, update.Verify)

	defer func() {
		if r := recover(); r != nil {
			diag.Crash(r, debug.Stack())
			wui.MsgError(nil, "web4win", "web4win crashed", fmt.Sprintf("%v\n\n%s", r, debug.Stack()))
			os.Exit(2)
		}
	}()

	// The page to open. "--demo" shows the start page and keeps nothing, for
	// screenshots.
	start := strings.Join(os.Args[1:], " ")
	demo := start == "--demo" || start == "/demo"
	if demo {
		start = ""
	}
	diag.Exit(ui.Run(version, start, demo))
}
