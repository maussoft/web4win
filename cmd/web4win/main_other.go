//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "web4win is a Windows application; build it with GOOS=windows, or try cmd/web4png")
	os.Exit(1)
}
