// Command web4win is a web browser without JavaScript.
package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/maussoft/web4win/internal/diag"
	"github.com/maussoft/web4win/internal/sdlui"
)

// version is set at build time (-ldflags -X main.version=...).
var version = "dev"

func main() {
	runtime.LockOSThread() // SDL wants its events on the main thread
	diag.Start("web4win", version)
	defer func() {
		if r := recover(); r != nil {
			diag.Crash(r, debug.Stack())
			fmt.Fprintf(os.Stderr, "web4win crashed: %v\n\n%s", r, debug.Stack())
			os.Exit(2)
		}
	}()
	diag.Exit(sdlui.Run(version, strings.Join(os.Args[1:], " ")))
}
