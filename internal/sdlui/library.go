//go:build linux

package sdlui

import (
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/Zyko0/go-sdl3/bin/binsdl"
)

// loadSDL loads the SDL library that is embedded in the program. That
// writes it to a temporary folder, which is not needed once it is loaded:
// it goes at once, so that nothing stays behind when the program is killed.
// binsdl can do that only once.
var loadSDL = sync.OnceValue(func() error {
	dir, err := os.MkdirTemp("", "web4win-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	old, had := os.LookupEnv("TMPDIR")
	os.Setenv("TMPDIR", dir)
	binsdl.Load() // ends the program when it fails
	if had {
		os.Setenv("TMPDIR", old)
	} else {
		os.Unsetenv("TMPDIR")
	}
	// It also takes the signals, to remove its folder, and then does not
	// end the program.
	signal.Reset(os.Interrupt, syscall.SIGTERM, syscall.SIGQUIT)
	return nil
})
