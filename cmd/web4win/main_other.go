//go:build !windows && !linux

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "web4win runs on Windows and Linux; build it for one of those, or try cmd/web4png")
	os.Exit(1)
}
