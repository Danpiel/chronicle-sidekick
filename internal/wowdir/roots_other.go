//go:build !windows

package wowdir

// platformRoots has nothing to add outside Windows.
func platformRoots() []string { return nil }
