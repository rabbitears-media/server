// Package lifetime ties the processes the server starts to its own life.
package lifetime

// BindChildren is not written yet on Windows.
func BindChildren() error { return nil }
