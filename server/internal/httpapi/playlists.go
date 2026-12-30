package httpapi

import (
	"context"
	"errors"
	"strings"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/collection"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/playlist"
	"github.com/rabbitears-media/server/server/internal/service"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// Playlists: under a profile a playlist is that profile's own or shared
// with it; any other is not found. Kids own none and only read what is
// shared with them.

// playlistProfile resolves the profile a playlist request names. Anything
// beyond reading, for a kid's profile or while a kid is active, is
// forbidden.
func (s *Server) playlistProfile(ctx context.Context, profileID uid.ID, need string) (*account.Account, error) {
	who, err := s.profile(ctx, profileID)
	if err == nil && need != playlist.Read && (who.Kind == account.Kid || caller(ctx).asKid()) {
		return nil, errForbidden
	}
	return who, err
}

// playlistOf finds a playlist the profile owns or that is shared with it,
// else not found; access short of need is forbidden.
func (s *Server) playlistOf(ctx context.Context, profileID, id uid.ID, need string) (*playlist.Playlist, error) {
	if _, err := s.playlistProfile(ctx, profileID, need); err != nil {
		return nil, err
	}
	p, err := s.svc.Playlists.Repo().Get(id)
	if err != nil {
		return nil, err
	}
	_, err = s.svc.Playlists.Check(p, profileID, need)
	if err == nil && need == playlist.Write && p.Smart {
		err = service.ErrSmartPlaylist
	}
	return p, playlistError(err)
}

func (s *Server) entryOf(p *playlist.Playlist, id uid.ID) (*playlist.Entry, error) {
	e, err := s.svc.Playlists.Repo().Entry(id)
	if err == nil && e.PlaylistID != p.ID {
		return nil, errNotFound
	}
	return e, err
}

func playlistName(name string) (string, error) {
	if name = strings.TrimSpace(name); name == "" {
		return "", invalid("name", "must not be blank")
	}
	return name, nil
}

func playlistError(err error) error {
	switch {
	case errors.Is(err, service.ErrPlaylistKindLocked):
		return fail(409, api.ErrorCodeConflict, err.Error())
	case errors.Is(err, service.ErrWrongPlaylistKind):
		return invalid("itemId", err.Error())
	case errors.Is(err, service.ErrEditionRequired), errors.Is(err, service.ErrNotItsEdition):
		return invalid("editionId", err.Error())
	case errors.Is(err, service.ErrNotShared):
		return errNotFound
	case errors.Is(err, service.ErrAccessDenied):
		return errForbidden
	case errors.Is(err, service.ErrShareTarget):
		return invalid("profileId", err.Error())
	case errors.Is(err, service.ErrHouseholdShareTarget):
		return invalid("householdId", err.Error())
	case errors.Is(err, service.ErrKidReadsOnly):
		return invalid("access", err.Error())
	case errors.Is(err, service.ErrStationPlaylist), errors.Is(err, service.ErrPlaylistOnAir), errors.Is(err, service.ErrSmartPlaylist):
		return fail(409, api.ErrorCodeConflict, err.Error())
	case errors.Is(err, db.ErrConflict):
		return fail(409, api.ErrorCodeConflict, "already shared with that profile")
	}
	return err
}

// withShows is each catalog item with its show beside a season or episode
// (nil beside anything else), with paths as the caller sees them, the items
// and the shows each read at once.
func (s *Server) withShows(ctx context.Context, its []*item.Item, admin bool) ([]api.Item, []*api.Item, error) {
	var ups []*item.Item
	for _, it := range its {
		if it.Kind != item.Season && it.Kind != item.Episode {
			continue
		}
		up, err := s.svc.Items.Repo().Get(*it.ParentID)
		if err == nil && up.Kind == item.Season {
			up, err = s.svc.Items.Repo().Get(*up.ParentID)
		}
		if err != nil {
			return nil, nil, err
		}
		ups = append(ups, up)
	}
	vs, err := s.items(ctx, its, admin)
	if err != nil {
		return nil, nil, err
	}
	upVs, err := s.items(ctx, ups, admin)
	if err != nil {
		return nil, nil, err
	}
	shows := make([]*api.Item, len(its))
	for i, it := range its {
		if it.Kind == item.Season || it.Kind == item.Episode {
			shows[i], upVs = &upVs[0], upVs[1:]
		}
	}
	return vs, shows, nil
}

// toEntry fills the one of item, artist, album, song, video, channel or
// collection that the entry's kind calls for, and what it stands for in the play order now.
func (s *Server) toEntry(ctx context.Context, e *playlist.Entry) (api.PlaylistEntry, error) {
	var t playlist.Total
	var err error
	if t.Count, t.DurationMs, err = s.svc.Playlists.Repo().EntryTotals(e.ID, browse(ctx)); err != nil {
		return api.PlaylistEntry{}, err
	}
	w, err := s.svc.Playlists.Repo().EntriesWatch(nil, &e.ID, caller(ctx).profile.ID, browse(ctx))
	if err != nil {
		return api.PlaylistEntry{}, err
	}
	return one(s.entriesWith(ctx, []*playlist.Entry{e}, map[uid.ID]playlist.Total{e.ID: t}, w))
}

// entryStep is the watch step of an entry of kind whose rows are w: a
// title's own, a container's over its rows, 100 for no row; nil for music.
func entryStep(kind api.PlaylistEntryKind, w playlist.Watch) *api.WatchStep {
	switch kind {
	case api.PlaylistEntryKindSong, api.PlaylistEntryKindAlbum, api.PlaylistEntryKindArtist:
		return nil
	case api.PlaylistEntryKindMovie, api.PlaylistEntryKindEpisode, api.PlaylistEntryKindVideo:
		if w.Count > 0 {
			return step(watchstate.TitleStep(w.Watched > 0, w.PositionMs, w.DurationMs))
		}
	}
	return step(watchstate.ContainerStep(w.Count, w.Watched, w.Started))
}

// entriesWith is toEntry of each entry with its totals and watch already
// counted, the catalog items of all of them read at once.
func (s *Server) entriesWith(ctx context.Context, es []*playlist.Entry, totals map[uid.ID]playlist.Total,
	watch map[uid.ID]playlist.Watch) ([]api.PlaylistEntry, error) {
	out := make([]api.PlaylistEntry, len(es))
	var its []*item.Item
	var at []int
	for i, e := range es {
		v, it, err := s.entryWith(ctx, e, totals[e.ID], watch[e.ID])
		if err != nil {
			return nil, err
		}
		out[i] = v
		if it != nil {
			its, at = append(its, it), append(at, i)
		}
	}
	vs, shows, err := s.withShows(ctx, its, caller(ctx).asAdmin())
	if err != nil {
		return nil, err
	}
	for k, i := range at {
		out[i].Item, out[i].Show = &vs[k], shows[k]
	}
	return out, nil
}

// entryWith is one entry of entriesWith, but for a catalog item's Item and
// Show: it answers that item for the caller to fill them.
func (s *Server) entryWith(ctx context.Context, e *playlist.Entry, t playlist.Total, w playlist.Watch) (api.PlaylistEntry, *item.Item, error) {
	out := api.PlaylistEntry{Id: e.ID, PlaylistId: e.PlaylistID, Position: e.Position, Rank: &e.Rank, AddedAt: e.AddedAt, ItemCount: t.Count, DurationMs: t.DurationMs,
		CreatedAt: e.CreatedAt, ModifiedAt: e.ModifiedAt}
	var err error
	if out.CreatedBy, out.ModifiedBy, err = s.editors(ctx, e.CreatedBy, e.ModifiedBy); err != nil {
		return out, nil, err
	}
	if e.CollectionID != nil {
		c, err := s.svc.Collections.Repo().Get(*e.CollectionID)
		if err != nil {
			return out, nil, err
		}
		art, err := s.svc.Collections.Repo().Art(c.ID, browse(ctx))
		if err != nil {
			return out, nil, err
		}
		view := &collection.View{Collection: *c, MovieCount: out.ItemCount, Art: art}
		if err = s.watched(ctx, view); err != nil {
			return out, nil, err
		}
		v := toCollection(view)
		out.Kind, out.CollectionId, out.Collection = api.PlaylistEntryKindCollection, e.CollectionID, &v
		out.WatchStep = entryStep(out.Kind, w)
		return out, nil, nil
	}
	it, err := s.svc.Items.Repo().Get(*e.ItemID)
	if err != nil {
		return out, nil, err
	}
	out.ItemId, out.Kind = e.ItemID, api.PlaylistEntryKind(it.Kind)
	out.WatchStep = entryStep(out.Kind, w)
	if e.EditionID != nil {
		name, err := s.editionName(it.ID, *e.EditionID)
		if err != nil {
			return out, nil, err
		}
		out.EditionId, out.EditionName = e.EditionID, name
	}
	only := item.MusicFilter{IDs: []uid.ID{it.ID}, AccountID: &caller(ctx).profile.ID, Clean: clean(ctx)}
	switch it.Kind {
	case item.Song:
		v, err := one(s.svc.Music.Repo().Songs(only))
		if err != nil {
			return out, nil, err
		}
		song := toSong(v)
		out.Song = &song
	case item.Album:
		views, err := s.svc.Music.Repo().Albums(only)
		if err != nil {
			return out, nil, err
		}
		v, err := one(s.musicAlbums(views))
		out.Album = &v
		return out, nil, err
	case item.Artist:
		views, err := s.svc.Music.Repo().Artists(only)
		if err != nil {
			return out, nil, err
		}
		v, err := one(s.musicArtists(views))
		out.Artist = &v
		return out, nil, err
	case item.Video:
		out.Video, err = s.video(ctx, it.ID)
		return out, nil, err
	case item.Channel:
		out.Channel, err = s.channel(ctx, it.ID)
		return out, nil, err
	default:
		return out, it, nil
	}
	return out, nil, nil
}

// ListPlaylists pages by name the profile's playlists and those shared
// with it.
func (s *Server) ListPlaylists(ctx context.Context, r api.ListPlaylistsRequestObject) (api.ListPlaylistsResponseObject, error) {
	limit, offset := paging(r.Params.Limit, r.Params.Offset)
	out := api.ListPlaylists200JSONResponse{Items: []api.Playlist{}}
	who, err := s.playlistProfile(ctx, r.ProfileId, playlist.Read)
	if err != nil {
		return nil, err
	}
	a := service.AudienceFor(who)
	rows, err := s.svc.Playlists.Repo().List(r.ProfileId, enumStr(r.Params.Kind), a, limit+1, offset)
	if err != nil {
		return nil, err
	}
	if out.Total, err = s.svc.Playlists.Repo().Count(r.ProfileId, enumStr(r.Params.Kind), a); err != nil {
		return nil, err
	}
	rows, out.NextOffset = window(rows, limit, offset)
	for _, p := range rows {
		v, err := s.toPlaylist(ctx, p, r.ProfileId)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// CreatePlaylist makes an empty playlist.
func (s *Server) CreatePlaylist(ctx context.Context, r api.CreatePlaylistRequestObject) (api.CreatePlaylistResponseObject, error) {
	if _, err := s.playlistProfile(ctx, r.ProfileId, service.Owner); err != nil {
		return nil, err
	}
	name, err := playlistName(r.Body.Name)
	if err != nil {
		return nil, err
	}
	p := &playlist.Playlist{ID: or(r.Body.Id, uid.ID{}), AccountID: r.ProfileId, Name: name, Kind: string(r.Body.Kind)}
	if err := s.svc.Playlists.Repo().Create(p, actor(ctx)); err != nil {
		return nil, err
	}
	v, err := s.toPlaylist(ctx, p, r.ProfileId)
	return api.CreatePlaylist201JSONResponse(v), err
}

// GetPlaylist returns one playlist the profile owns or that is shared with it.
func (s *Server) GetPlaylist(ctx context.Context, r api.GetPlaylistRequestObject) (api.GetPlaylistResponseObject, error) {
	p, err := s.playlistOf(ctx, r.ProfileId, r.PlaylistId, playlist.Read)
	if err != nil {
		return nil, err
	}
	v, err := s.toPlaylist(ctx, p, r.ProfileId)
	return api.GetPlaylist200JSONResponse(v), err
}

// ReplacePlaylist renames a playlist, and changes its kind while it is empty.
func (s *Server) ReplacePlaylist(ctx context.Context, r api.ReplacePlaylistRequestObject) (api.ReplacePlaylistResponseObject, error) {
	if err := sameID(r.Body.Id, r.PlaylistId); err != nil {
		return nil, err
	}
	p, err := s.playlistOf(ctx, r.ProfileId, r.PlaylistId, service.Owner)
	if err != nil {
		return nil, err
	}
	name, err := playlistName(r.Body.Name)
	if err != nil {
		return nil, err
	}
	if err := s.svc.Playlists.Rename(p, name, string(r.Body.Kind), actor(ctx)); err != nil {
		return nil, playlistError(err)
	}
	v, err := s.toPlaylist(ctx, p, r.ProfileId)
	return api.ReplacePlaylist200JSONResponse(v), err
}

// DeletePlaylist deletes a playlist with its entries and shares, unless one
// of its owner's stations plays it.
func (s *Server) DeletePlaylist(ctx context.Context, r api.DeletePlaylistRequestObject) (api.DeletePlaylistResponseObject, error) {
	p, err := s.playlistOf(ctx, r.ProfileId, r.PlaylistId, service.Owner)
	if err != nil {
		return nil, err
	}
	return api.DeletePlaylist204Response{}, playlistError(s.svc.Playlists.Delete(p))
}

// ListPlaylistEntries pages a playlist's entries in order, for a kid only
// those that stand for something the kid may play.
func (s *Server) ListPlaylistEntries(ctx context.Context, r api.ListPlaylistEntriesRequestObject) (api.ListPlaylistEntriesResponseObject, error) {
	p, err := s.playlistOf(ctx, r.ProfileId, r.PlaylistId, playlist.Read)
	if err != nil {
		return nil, err
	}
	limit, offset := paging(r.Params.Limit, r.Params.Offset)
	rows, err := s.svc.Playlists.Repo().Entries(p.ID, browse(ctx), limit+1, offset)
	if err != nil {
		return nil, err
	}
	totals, err := s.svc.Playlists.Repo().EntriesTotals(p.ID, browse(ctx))
	if err != nil {
		return nil, err
	}
	watch, err := s.svc.Playlists.Repo().EntriesWatch(&p.ID, nil, caller(ctx).profile.ID, browse(ctx))
	if err != nil {
		return nil, err
	}
	out := api.ListPlaylistEntries200JSONResponse{}
	rows, out.NextOffset = window(rows, limit, offset)
	out.Items, err = s.entriesWith(ctx, rows, totals, watch)
	return out, err
}

// ListPlaylistPlayOrder pages what playing the playlist plays to the active
// profile: each row a movie, episode, song or video it may see, with the entry it
// comes from.
func (s *Server) ListPlaylistPlayOrder(ctx context.Context, r api.ListPlaylistPlayOrderRequestObject) (api.ListPlaylistPlayOrderResponseObject, error) {
	p, err := s.playlistOf(ctx, r.ProfileId, r.PlaylistId, playlist.Read)
	if err != nil {
		return nil, err
	}
	limit, offset := paging(r.Params.Limit, r.Params.Offset)
	rows, err := s.svc.Playlists.Repo().PlayOrder(p.ID, browse(ctx), limit+1, offset)
	if err != nil {
		return nil, err
	}
	out := api.ListPlaylistPlayOrder200JSONResponse{Items: []api.PlaylistPlayOrderItem{}}
	rows, out.NextOffset = window(rows, limit, offset)
	var songIDs []uid.ID
	for _, row := range rows {
		if row.Kind == item.Song {
			songIDs = append(songIDs, row.ItemID)
		}
	}
	songs := map[uid.ID]*item.SongView{}
	if len(songIDs) > 0 {
		views, err := s.svc.Music.Repo().Songs(item.MusicFilter{IDs: songIDs, Limit: len(songIDs)})
		if err != nil {
			return nil, err
		}
		for _, v := range views {
			songs[v.ID] = v
		}
	}
	names := map[uid.ID]*string{}
	var its []*item.Item
	var at []int
	for _, row := range rows {
		v := api.PlaylistPlayOrderItem{EntryId: *row.EntryID, ItemId: row.ItemID, Kind: api.PlaylistEntryKind(row.Kind), DurationMs: row.RuntimeMs}
		if row.EditionID != nil {
			name, ok := names[*row.EditionID]
			if !ok {
				var err error
				if name, err = s.editionName(row.ItemID, *row.EditionID); err != nil {
					return nil, err
				}
				names[*row.EditionID] = name
			}
			v.EditionId, v.EditionName = row.EditionID, name
		}
		if sv, ok := songs[row.ItemID]; ok {
			song := toSong(sv)
			v.Song, v.DurationMs = &song, sv.DurationMs
		} else if row.Kind == item.Video {
			if v.Video, err = s.video(ctx, row.ItemID); err != nil {
				return nil, err
			}
		} else {
			it, err := s.svc.Items.Repo().Get(row.ItemID)
			if err != nil {
				return nil, err
			}
			its, at = append(its, it), append(at, len(out.Items))
		}
		out.Items = append(out.Items, v)
	}
	vs, shows, err := s.withShows(ctx, its, caller(ctx).asAdmin())
	if err != nil {
		return nil, err
	}
	for k, i := range at {
		out.Items[i].Item, out.Items[i].Show = &vs[k], shows[k]
	}
	return out, nil
}

// AddPlaylistEntry adds an item or collection the profile may see, if the
// playlist holds that kind of thing.
func (s *Server) AddPlaylistEntry(ctx context.Context, r api.AddPlaylistEntryRequestObject) (api.AddPlaylistEntryResponseObject, error) {
	p, err := s.playlistOf(ctx, r.ProfileId, r.PlaylistId, playlist.Write)
	if err != nil {
		return nil, err
	}
	in := r.Body
	if (in.ItemId == nil) == (in.CollectionId == nil) {
		return nil, invalid("itemId", "name exactly one of itemId and collectionId")
	}
	rank, err := entryRank(*in)
	if err != nil {
		return nil, err
	}
	var e *playlist.Entry
	if in.CollectionId != nil {
		if in.EditionId != nil {
			return nil, invalid("editionId", service.ErrNotItsEdition.Error())
		}
		v, err := s.seenCollection(ctx, *in.CollectionId)
		if err != nil {
			return nil, err
		}
		if e, err = s.svc.Playlists.AddCollection(p, &v.Collection, in.Position, rank, in.Id, actor(ctx)); errors.Is(err, service.ErrWrongPlaylistKind) {
			return nil, invalid("collectionId", err.Error())
		} else if err != nil {
			return nil, err
		}
	} else {
		it, err := s.seen(ctx, *in.ItemId)
		if err != nil {
			return nil, err
		}
		if e, err = s.svc.Playlists.AddEntry(p, it, in.EditionId, in.Position, rank, in.Id, actor(ctx)); err != nil {
			return nil, playlistError(err)
		}
	}
	v, err := s.toEntry(ctx, e)
	return api.AddPlaylistEntry201JSONResponse(v), err
}

// GetPlaylistEntry returns one entry; to a kid, one that stands for
// nothing the kid may play is not found.
func (s *Server) GetPlaylistEntry(ctx context.Context, r api.GetPlaylistEntryRequestObject) (api.GetPlaylistEntryResponseObject, error) {
	p, err := s.playlistOf(ctx, r.ProfileId, r.PlaylistId, playlist.Read)
	if err != nil {
		return nil, err
	}
	e, err := s.entryOf(p, r.EntryId)
	if err != nil {
		return nil, err
	}
	if a := browse(ctx); a.Kid || a.HideKids {
		if n, _, err := s.svc.Playlists.Repo().EntryTotals(e.ID, a); err != nil || n == 0 {
			return nil, orNotFound(err)
		}
	}
	v, err := s.toEntry(ctx, e)
	return api.GetPlaylistEntry200JSONResponse(v), err
}

// ReplacePlaylistEntry moves an entry; its item or collection cannot change.
func (s *Server) ReplacePlaylistEntry(ctx context.Context, r api.ReplacePlaylistEntryRequestObject) (api.ReplacePlaylistEntryResponseObject, error) {
	p, err := s.playlistOf(ctx, r.ProfileId, r.PlaylistId, playlist.Write)
	if err != nil {
		return nil, err
	}
	e, err := s.entryOf(p, r.EntryId)
	if err != nil {
		return nil, err
	}
	if err := sameID(r.Body.Id, e.ID); err != nil {
		return nil, err
	}
	if !equalIDs(r.Body.ItemId, e.ItemID) || !equalIDs(r.Body.CollectionId, e.CollectionID) {
		return nil, invalid("itemId", "an entry only moves; add the other item instead")
	}
	if r.Body.EditionId != nil && !equalIDs(r.Body.EditionId, e.EditionID) {
		return nil, invalid("editionId", "an entry keeps its edition; add the other edition instead")
	}
	rank, err := entryRank(*r.Body)
	if err != nil {
		return nil, err
	}
	if rank != "" {
		err = s.svc.Playlists.Repo().RankEntry(e.ID, rank, actor(ctx))
	} else {
		err = s.svc.Playlists.Repo().MoveEntry(e.ID, r.Body.Position, actor(ctx))
	}
	if err != nil {
		return nil, err
	}
	if e, err = s.entryOf(p, e.ID); err != nil {
		return nil, err
	}
	v, err := s.toEntry(ctx, e)
	return api.ReplacePlaylistEntry200JSONResponse(v), err
}

// equalIDs reports whether two optional ids are both absent or equal.
func equalIDs(a, b *uid.ID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// entryRank is the rank an entry input names, "" for none.
func entryRank(in api.PlaylistEntryInput) (string, error) {
	if in.Rank == nil {
		return "", nil
	}
	if in.Position != nil {
		return "", invalid("rank", "send position or rank, not both")
	}
	if err := playlist.ValidKey(*in.Rank); err != nil {
		return "", invalid("rank", err.Error())
	}
	return *in.Rank, nil
}

// RemovePlaylistEntry removes one entry; later ones move up.
func (s *Server) RemovePlaylistEntry(ctx context.Context, r api.RemovePlaylistEntryRequestObject) (api.RemovePlaylistEntryResponseObject, error) {
	p, err := s.playlistOf(ctx, r.ProfileId, r.PlaylistId, playlist.Write)
	if err != nil {
		return nil, err
	}
	e, err := s.entryOf(p, r.EntryId)
	if err != nil {
		return nil, err
	}
	return api.RemovePlaylistEntry204Response{}, s.svc.Playlists.Repo().RemoveEntry(e.ID)
}

// editionName is the name a playlist row shows for its edition: nil while
// the title has at most one edition with files, so a lone cut goes unnamed.
func (s *Server) editionName(itemID, editionID uid.ID) (*string, error) {
	eds, err := s.svc.Editions.Repo().ForItem(itemID)
	if err != nil || len(eds) < 2 {
		return nil, err
	}
	ed, err := s.svc.Editions.Repo().Get(editionID)
	if err != nil {
		return nil, err
	}
	return &ed.Name, nil
}
