package main

import "os"

// appDir is the per-user folder that holds the database by default:
// %LocalAppData%, not the roaming %AppData% os.UserConfigDir names, since
// the database and the caches beside it are large and belong to this
// machine.
func appDir() (string, error) { return os.UserCacheDir() }
