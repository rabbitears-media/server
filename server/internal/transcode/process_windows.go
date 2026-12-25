package transcode

import "os"

// pause, resume and lowerPriority are not written yet on Windows.
func pause(*os.Process) error { return nil }

func resume(*os.Process) error { return nil }

func lowerPriority(*os.Process) {}

// KillOrphans has nothing to kill on Windows: the server holds its
// processes in a job that Windows ends when the server exits, however it
// exits, so no encoder outlives it.
func KillOrphans(string) error { return nil }
