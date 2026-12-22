package httpapi

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/tmdb"
)

// creditSources are the services and programs the server calls or runs.
var creditSources = []api.CreditSource{
	{Name: "TMDB", Url: "https://www.themoviedb.org", Notice: tmdb.Attribution},
	{Name: "MusicBrainz", Url: "https://musicbrainz.org", Notice: "Music metadata comes from MusicBrainz."},
	{Name: "Cover Art Archive", Url: "https://coverartarchive.org", Notice: "Album covers come from the Cover Art Archive."},
	{Name: "YouTube", Url: "https://www.youtube.com", Notice: "Channel pictures come from YouTube."},
	{Name: "FFmpeg", Url: "https://ffmpeg.org", Notice: "Media is read and converted with FFmpeg."},
}

var gravatarSource = api.CreditSource{Name: "Gravatar", Url: "https://gravatar.com", Notice: "Profile pictures come from Gravatar."}

// GetCredits lists the sources and tools the server uses, and what its
// extensions credit.
func (s *Server) GetCredits(context.Context, api.GetCreditsRequestObject) (api.GetCreditsResponseObject, error) {
	out := api.Credits{Sources: slices.Clone(creditSources), Extensions: []api.ExtensionCredits{}}
	if s.gravatarOn() {
		out.Sources = append(out.Sources, gravatarSource)
	}
	slices.SortFunc(out.Sources, func(a, b api.CreditSource) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	es, err := s.svc.Extensions.List()
	if err != nil {
		return nil, err
	}
	for _, e := range es {
		if len(e.Credits) == 0 {
			continue
		}
		credits := make([]api.ExtensionCredit, len(e.Credits))
		for i, c := range e.Credits {
			credits[i] = api.ExtensionCredit{Name: c.Name, Url: c.URL, License: c.License, Notice: optStr(c.Notice)}
		}
		out.Extensions = append(out.Extensions, api.ExtensionCredits{Id: e.ID, Name: e.Name, Credits: credits})
	}
	slices.SortStableFunc(out.Extensions, func(a, b api.ExtensionCredits) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return api.GetCredits200JSONResponse(out), nil
}
