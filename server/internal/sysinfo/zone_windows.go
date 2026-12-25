package sysinfo

// TimeZone is empty on Windows: Go ignores TZ there and keeps local time
// in the zone Windows reports, which has no IANA name.
func TimeZone() string { return "" }
