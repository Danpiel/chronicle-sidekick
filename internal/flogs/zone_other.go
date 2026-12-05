//go:build !windows

package flogs

import (
	"os"
	"path/filepath"
	"strings"
)

// systemZone is the IANA name /etc/localtime links to, "" when it is not a link into a zoneinfo folder.
func systemZone() string {
	target, err := os.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	target = filepath.ToSlash(target)
	if _, name, ok := strings.Cut(target, "zoneinfo/"); ok {
		return name
	}
	return ""
}
