package script

import (
	_ "embed"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the time zones of Intl, also on Windows

	"github.com/dop251/goja"
)

//go:embed intl.js
var intlSource string

var intlProgram = goja.MustCompile("intl.js", intlSource, true)

// installIntl runs intl.js, which makes Intl, with the time zones of Go.
func (p *Page) installIntl() {
	vm := p.vm
	n := vm.NewObject()
	n.Set("localZone", func(c goja.FunctionCall) goja.Value { return vm.ToValue(localZone()) })
	n.Set("zoneName", func(c goja.FunctionCall) goja.Value {
		loc := zone(c.Argument(0).String())
		if loc == nil {
			return vm.ToValue("")
		}
		return vm.ToValue(loc.String())
	})
	n.Set("zoneOffset", func(c goja.FunctionCall) goja.Value {
		loc := zone(c.Argument(0).String())
		if loc == nil {
			loc = time.Local
		}
		name, off := time.UnixMilli(c.Argument(1).ToInteger()).In(loc).Zone()
		return vm.NewArray(off/60, name)
	})
	n.Set("zones", func(c goja.FunctionCall) goja.Value {
		out := make([]any, len(commonZones))
		for i, z := range commonZones {
			out[i] = z
		}
		return vm.NewArray(out...)
	})
	vm.Set("__intl", n)
	if _, err := vm.RunProgram(intlProgram); err != nil {
		panic(fmt.Sprintf("intl.js does not run: %v", err)) // a bug
	}
}

var zones sync.Map // of the names asked for, *time.Location or nil

// zone returns the time zone of an IANA name, matched without regard to
// case, or nil.
func zone(name string) *time.Location {
	if v, ok := zones.Load(name); ok {
		loc, _ := v.(*time.Location)
		return loc
	}
	var loc *time.Location
	if name != "" && name != "Local" && !strings.Contains(name, "..") {
		if l, err := time.LoadLocation(name); err == nil {
			loc = l
		} else {
			for _, z := range commonZones {
				if strings.EqualFold(z, name) {
					loc, _ = time.LoadLocation(z)
					break
				}
			}
		}
	}
	zones.Store(name, loc)
	return loc
}

// localZone returns the IANA name of the local time zone, or one of
// Etc/GMT with its offset when it is not known.
func localZone() string {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" && zone(tz) != nil {
		return tz
	}
	if runtime.GOOS != "windows" {
		if l, err := os.Readlink("/etc/localtime"); err == nil {
			if i := strings.Index(l, "zoneinfo/"); i >= 0 && zone(l[i+9:]) != nil {
				return l[i+9:]
			}
		}
		if b, err := os.ReadFile("/etc/timezone"); err == nil {
			if tz := strings.TrimSpace(string(b)); zone(tz) != nil {
				return tz
			}
		}
	}
	_, off := time.Now().Zone()
	if off == 0 {
		return "UTC"
	}
	if off%3600 == 0 {
		// The signs of Etc/GMT are the other way round.
		if off > 0 {
			return fmt.Sprintf("Etc/GMT-%d", off/3600)
		}
		return fmt.Sprintf("Etc/GMT+%d", -off/3600)
	}
	return "UTC"
}

// commonZones are the time zones that Intl.supportedValuesOf lists.
var commonZones = []string{
	"Africa/Cairo", "Africa/Johannesburg", "Africa/Lagos", "Africa/Nairobi", "America/Anchorage", "America/Argentina/Buenos_Aires",
	"America/Bogota", "America/Chicago", "America/Denver", "America/Halifax", "America/Los_Angeles", "America/Mexico_City",
	"America/New_York", "America/Phoenix", "America/Santiago", "America/Sao_Paulo", "America/Toronto", "America/Vancouver",
	"Asia/Bangkok", "Asia/Dhaka", "Asia/Dubai", "Asia/Hong_Kong", "Asia/Jakarta", "Asia/Jerusalem", "Asia/Karachi", "Asia/Kolkata",
	"Asia/Manila", "Asia/Seoul", "Asia/Shanghai", "Asia/Singapore", "Asia/Taipei", "Asia/Tehran", "Asia/Tokyo",
	"Atlantic/Reykjavik", "Australia/Adelaide", "Australia/Brisbane", "Australia/Melbourne", "Australia/Perth", "Australia/Sydney",
	"Europe/Amsterdam", "Europe/Athens", "Europe/Berlin", "Europe/Brussels", "Europe/Dublin", "Europe/Helsinki", "Europe/Istanbul",
	"Europe/Lisbon", "Europe/London", "Europe/Madrid", "Europe/Moscow", "Europe/Paris", "Europe/Prague", "Europe/Rome",
	"Europe/Stockholm", "Europe/Vienna", "Europe/Warsaw", "Europe/Zurich", "Pacific/Auckland", "Pacific/Honolulu", "UTC",
}
