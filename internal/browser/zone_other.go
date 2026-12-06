//go:build !windows

package browser

func markOfTheWeb(path, url string) {}

func downloadsFolder() string { return "" }
