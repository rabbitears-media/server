package scan

// watchBudget bounds memory rather than handles on Windows: fsnotify gives
// every watched folder its own 64 KiB change buffer, and the budget charges
// every entry, so the buffers take at most 512 MiB, and about 128 MiB where
// folders hold four entries each.
func watchBudget() int { return 8192 }
