# Rabbit Ears
A self-hosted open-source media server for movies, TV, music and YouTube videos.

------------------------------------------------------------------------
## What?
A simplified & opinionated all-in-one alternative for Plex, Navidrome, ErsatzTV,
and TubeArchivist with native apps for many screen types.
- Libraries: Movies, Shows, Music, YouTube
- Clients for: web, iOS, tvOS, macOS, Android, Roku
- Playback: Direct play, remuxing, audio/video transcoding
- Smart playlists: rules-based dynamic playlists
- Households: Manage access & visibility for friends & family
- Kid accounts: Control age-appropriate content visibility
- Stations: Easy-to-configure streaming channels; no more analysis paralysis
- Occasions: Seasonal movies and shows on Home while their occasion is near
- Watch Together: Synchronized playback with someone else
- Downloads: For offline consumption

------------------------------------------------------------------------
## Why?
I don't like surveillance capitalism. I like privacy, data sovereignty, and
convenience, which don't often go together.

------------------------------------------------------------------------
## Building
- Server: macOS on Apple silicon or Linux, Go, and `ffmpeg` with libx264
  and libx265 and `ffprobe`; on Linux also `pkill` (procps).
- Fixtures, which the integration and end-to-end tests use: `python3` and
  `ffmpeg` with libmp3lame.
- Web client, and the server's `make build`, which embeds it: Node LTS. Its
  end-to-end tests: Google Chrome.
- `make deps` installs the rest.
- LAN discovery: on Linux, `avahi-utils` with `avahi-daemon` running; in
  Docker, host networking.
- Each of these at its latest stable release; an older one, such as the
  ffmpeg 6 some distributions ship, is not supported.
- `make release` tags a version once CI is green; the tag publishes the
  release.

------------------------------------------------------------------------
## Docker
Each release publishes `ghcr.io/rabbitears-media/server` for amd64 and arm64,
tagged `<version>`, `<major>.<minor>` and `latest`.
[server/docker/compose.yaml](server/docker/compose.yaml) runs it.
- Data: the `/data` volume holds the database and every cache, image and
  preview (`RABBIT_EARS_DB=/data/rabbit-ears.db`; `RABBIT_EARS_DATA` defaults
  beside it). The server runs as user and group 1000, which a bind-mounted
  `/data` must be writable by.
- Media: mount each folder read-only, such as under `/media`, and give the
  libraries those paths.
- Environment: `RABBIT_EARS_PORT` (8477), `RABBIT_EARS_URL`,
  `RABBIT_EARS_TMDB_KEY` and `TZ`; `docker run --rm <image> --help` lists
  them all.
- Networking: host networking, so LAN clients find the server by its UDP
  discovery, and by Bonjour only when `/run/dbus` is mounted from a host
  running `avahi-daemon`. On a bridge network, publish `8477/tcp`; clients
  then need the server's address.
- GPU passthrough: the compose file's `/dev/dri` (Intel Quick Sync, VAAPI)
  and NVIDIA (NVIDIA Container Toolkit) stanzas. The image's ffmpeg can use
  them; the server converts video only in software on Linux so far.
- A forgotten password: `docker exec <container> rabbit-ears reset-password
  <email>`.
- ffmpeg is Jellyfin's build, under the GPL; the image's
  `/usr/share/doc/rabbit-ears/NOTICE` says where its source is.

`make -C server docker` builds the image for this machine as
`ghcr.io/rabbitears-media/server:dev`, and `make -C server docker-test`
smoke-tests it, as ci does. `gh workflow run image.yaml -f tags=edge -r
<branch>` publishes a branch's build under the tags given.

------------------------------------------------------------------------
## Repository
- `server/` Go server and OpenAPI spec.
- `web/` TypeScript web client (distributed with the server).
- `scripts/` internal & dev tooling.
- `fixtures/` CC media for integration tests, fetched by `make fixtures`, and
  `watch-step.json`, the watch step cases every client's tests check.
- [docs/deprecations.md](docs/deprecations.md) what the API and sync schema
  deprecate, and how each still serves older clients.
- `screenshots/` store screenshots, written by `make screenshots` from the
  demo server; [docs/manual-checks.md](docs/manual-checks.md) what a person
  checks on them.

The other clients have repositories of their own, each built against one
server release:
- `rabbit-ears-apple` macOS, iOS and Apple TV clients.
- `rabbit-ears-android` Android client.
- `rabbit-ears-roku` Roku client.


------------------------------------------------------------------------
*End of README*
