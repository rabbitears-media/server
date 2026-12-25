package scan

// watchBudget bounds memory rather than descriptors on Windows, which has
// handles to spare: fsnotify gives every watched folder its own 64 KiB
// change buffer, and the budget charges every entry, so this is at most a
// few hundred MiB for a library of typical folder sizes.
func watchBudget() int { return 32768 }
