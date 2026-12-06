//go:build windows

package browser

import (
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// markOfTheWeb writes the Zone.Identifier stream that tells Windows that
// a file came from the internet (zone 3), as other browsers do.
func markOfTheWeb(path, url string) {
	if strings.HasPrefix(url, "file:") {
		return
	}
	content := "[ZoneTransfer]\r\nZoneId=3\r\n"
	if strings.HasPrefix(url, "http") {
		content += "HostUrl=" + url + "\r\n"
	}
	os.WriteFile(path+":Zone.Identifier", []byte(content), 0o644)
}

// downloadsFolder returns the Downloads known folder.
func downloadsFolder() string {
	p, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
	if err != nil {
		return ""
	}
	return p
}
