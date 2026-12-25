//go:build !windows

package main

import "os"

// appDir is the per-user folder that holds the database by default.
func appDir() (string, error) { return os.UserConfigDir() }
