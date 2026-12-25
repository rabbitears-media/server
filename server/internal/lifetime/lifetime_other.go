//go:build !windows

// Package lifetime ties the processes the server starts to its own life.
package lifetime

// BindChildren does nothing here: each caller that starts a long-lived
// process ties it to the server itself, as discovery's leash and
// transcode.KillOrphans do.
func BindChildren() error { return nil }
