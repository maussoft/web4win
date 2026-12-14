//go:build !windows

package diag

type uiHook struct{}

func newUIHook() *uiHook { return nil }

func (*uiHook) install() {}
func (*uiHook) remove()  {}
