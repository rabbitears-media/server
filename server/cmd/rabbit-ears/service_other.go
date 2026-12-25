//go:build !windows

package main

// serveAsService reports false: only Windows has services of this kind.
func serveAsService() (bool, error) { return false, nil }
