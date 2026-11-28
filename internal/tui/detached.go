package tui

import (
	"os"
	"strings"
)

// hostName names a host, local for this machine.
func hostName(host string) string {
	if host == "" {
		return localName
	}
	return host
}

// localName is this machine's name, its short hostname, as cm names it by default.
var localName = func() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "local"
	}
	name, _, _ = strings.Cut(name, ".")
	return strings.ToLower(name)
}()
