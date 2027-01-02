package httpapi

import (
	"maps"
	"slices"
)

// features maps each name Health.features lists to the release that
// introduced it. A name is never removed or reused while a client floor
// still admits a client that may look for it.
var features = map[string]string{
	"artwork-width":                 "0.63.0", // GET /artwork/{store}/{name}?width=
	"diagnostic-report":             "0.61.0", // GET /diagnostics/report
	"events-exact-kinds":            "0.63.0", // GET /events?exact=true
	"favorites-filter":              "0.63.0", // listMusicAlbums, listMusicSongs and listYouTubeVideos favorite
	"list-order":                    "0.63.0", // listMusicAlbums, listMusicSongs, listYouTubeChannels and listYouTubeVideos order
	"request-events-to-requesters":  "0.63.0", // a request event reaches the profiles that requested it
	"request-update-if-modified-at": "0.63.0", // updateRequest ifModifiedAt
	"request-withdraw":              "0.64.0", // deleteRequest withdraw
	"show-runs":                     "0.65.0", // listShowRuns, getShowRun, putShowRun, deleteShowRun, startPlayback with showId, a progress event's showId, playButton on ShowProgress and SeasonProgress, dismissWatchState endRuns, deletePlaylistProgress, deleteCollectionProgress and deleteShowRun clearPosition
	"subtitle-mode":                 "0.65.0", // subtitleMode of setProfilePreferences, startPlayback and selectPlaybackTracks
	"watch-state-filters":           "0.63.0", // listWatchStates itemIds and kind, listShowProgress showIds
}

func featureNames() []string {
	return slices.Sorted(maps.Keys(features))
}
