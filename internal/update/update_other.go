//go:build !windows

package update

import "errors"

// verifySignature cannot check Authenticode outside Windows, so updates
// are never used there.
func verifySignature(string) error {
	return errors.New("signatures can only be checked on Windows")
}

// InstallOnExit does nothing outside Windows.
func (u *Updater) InstallOnExit(*Pending) {}
