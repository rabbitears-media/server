package scan

import (
	"os"
	"strconv"
	"strings"
)

// watchBudget is half the inotify watches the user may hold, leaving the
// rest to the user's other programs. Watches hold no descriptors.
func watchBudget() int {
	b, err := os.ReadFile("/proc/sys/fs/inotify/max_user_watches")
	n, perr := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || perr != nil {
		n = 8192 // the kernel's floor
	}
	return n / 2
}

// watchCost is what a root takes of the budget: a watch for every folder.
func watchCost(_, folders int) int { return folders }
