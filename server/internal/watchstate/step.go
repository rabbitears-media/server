package watchstate

// A watch step is how much of a title or container is watched, as the
// clients' marks draw it: 0 unwatched, 5 to 95 by fives partly, 100
// watched. fixtures/watch-step.json holds the cases every client's tests
// check.

// TitleStep is a movie's, episode's or video's step: 100 once watched, a
// rewatch included; 0 with no resume position; else the position's share
// of durationMs (nil or 0 when unknown, which counts as 5).
func TitleStep(watched bool, positionMs int64, durationMs *int64) int {
	switch {
	case watched:
		return 100
	case positionMs <= 0:
		return 0
	case durationMs == nil || *durationMs <= 0:
		return 5
	}
	return partly(positionMs, *durationMs)
}

// ContainerStep is the step of a container with total titles the profile
// may see, watched of them watched and started whether any has a resume
// position: 100 when empty or all are watched, 0 when none is watched or
// started, else the watched share. A caller's counts may disagree, as a
// playlist's rows of a collection and the collection's own unwatched
// count do, so no total is empty and a negative watched is none.
func ContainerStep(total, watched int, started bool) int {
	switch {
	case total <= 0 || watched >= total:
		return 100
	case watched <= 0 && !started:
		return 0
	}
	return partly(int64(max(watched, 0)), int64(total))
}

// partly is n's share of of as a percent rounded up to a multiple of 5,
// held to 5..95.
func partly(n, of int64) int {
	return int(min(max((n*20+of-1)/of*5, 5), 95))
}
