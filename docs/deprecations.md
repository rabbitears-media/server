# Deprecations
This document explains what is deprecated, since when, and how it serves older
clients for backwards compatibility.

------------------------------------------------------------------------
## Rules
- The spec marks each entry `deprecated: true` (a security scheme, which has
  no such field, `x-deprecated: true`) and names its replacement in
  `x-deprecated-reason`. A test fails when the spec deprecates something this
  document does not list.
- A deprecated field or operation keeps working, derived from its replacement. A
  client built against any release at or after "Since" uses the replacement
  instead.
- Nothing here is removed while a client floor (`info.x-client-floors`)
  still admits a client that reads or calls it.
- As per SemVer, only a major version may remove surface or materially modify
  behavior.

------------------------------------------------------------------------
## API fields
Each is still sent on every response that carried it.

| Field                                            | Since  | Replacement                                                    | Value now                                                                                |
|--------------------------------------------------|--------|----------------------------------------------------------------|------------------------------------------------------------------------------------------|
| `ShowProgress.nextEpisodeId`                     | 0.65.0 | `ShowProgress.playButton`                                      | As before, from what is watched alone, whatever the run of the show                      |
| `Track.isForced`                                 | 0.53.0 | `Track.forced`                                                 | `forced`                                                                                 |
| `EmailSettings.passwordSet`                      | 0.53.0 | `EmailSettings.hasPassword`                                    | `hasPassword`                                                                            |
| `MetadataSources.tmdbConfigured`                 | 0.53.0 | `MetadataSources.hasTmdbKey`                                   | `hasTmdbKey`                                                                             |
| `SsoProvider.clientSecretSet`                    | 0.53.0 | `SsoProvider.hasClientSecret`                                  | `hasClientSecret`                                                                        |
| `Session.bitrateBps`                             | 0.53.0 | `Session.bitrate`                                              | `bitrate`                                                                                |
| `Session.rungBitrateBps`                         | 0.53.0 | `Session.rungBitrate`                                          | `rungBitrate`                                                                            |
| `Session.measuredBitrateBps`                     | 0.53.0 | `Session.measuredBitrate`                                      | `measuredBitrate`                                                                        |
| `Session.encoder`                                | 0.53.0 | `Session.videoEncoder`                                         | `videoEncoder`, with `hardware` named `videotoolbox`                                     |
| `Station.ownerId`                                | 0.49.0 | `Station.mine`; on admin operations `Station.ownerAccountId`   | The owner, or `00000000-0000-7000-8000-000000000000` to a profile that does not see them |
| `Station.householdId`                            | 0.49.0 | `Station.mine`; on admin operations `Station.ownerHouseholdId` | The owner's household, or `00000000-0000-7000-8000-000000000000` with `ownerId`          |
| `DownloadBatchInput.quality`                     | 0.49.0 | `DownloadBatchTitle.quality`                                   | Applies to every title                                                                   |
| `DownloadResolveInput.targets`                   | 0.49.0 | `DownloadResolveInput.titles`                                  | As before, with `quality`; not combined with `titles`                                    |
| `DownloadResolveInput.quality`                   | 0.49.0 | `DownloadResolveInput.titles`                                  | As before, every target's; not combined with `titles`                                    |
| `Item.kidsContentOverride`                       | 0.41.0 | `Item.audience`                                                | Whether `audience` is `kids`; absent when `audience` is                                  |
| `YouTubeChannel.forKids`                         | 0.41.0 | `YouTubeChannel.audience`                                      | Whether `audience` is `everyone` or `kids`                                               |
| `WatchTogether.joinBy`                           | 0.38.0 | None; nothing ends then                                        | Five minutes after it opened                                                             |
| `WatchTogether.joinMsLeft`                       | 0.38.0 | None                                                           | Milliseconds to `joinBy` while waiting, else 0                                           |
| `WatchTogetherMember.role` (`WatchTogetherRole`) | 0.38.0 | None; members have no roles                                    | `host` for the earliest member, `guest` for every other                                  |

------------------------------------------------------------------------
## API operations
Each still answers as before, and still replays from an offline queue.

| Operation                  | Since  | Replacement     | Effect now                                                                                                                                                            |
|----------------------------|--------|-----------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `getAttribution`           | 0.58.0 | `getCredits`    | Answers TMDB's notice, as `getCredits` lists it among its sources                                                                                                     |
| `setKidsContent`           | 0.41.0 | `setAudience`   | `true` marks the movie or show `kids`. `false` marks it `everyone` when its rating alone makes it kids' content (G, TV-Y, TV-Y7, TV-G), and clears the mark otherwise |
| `clearKidsContent`         | 0.41.0 | `clearAudience` | Clears the mark                                                                                                                                                       |
| `setYouTubeChannelForKids` | 0.41.0 | `setAudience`   | `true` marks the channel `everyone`, and leaves one marked `kids` as it is. `false` clears the mark                                                                   |
| `setKidsContents`          | 0.41.0 | `setAudiences`  | Each movie or show as `setKidsContent`, each channel as `setYouTubeChannelForKids`                                                                                    |

An old client cannot mark a channel `kids` or anything `adults`.

------------------------------------------------------------------------
## API parameters
Each is still taken in place of its replacement; a request that sends both
is a bad_request.

| Parameter                | Since  | Replacement    | Effect now        |
|--------------------------|--------|----------------|-------------------|
| `getSyncChanges.since`   | 0.53.0 | `afterVersion` | As `afterVersion` |
| `getSyncChanges.cursor`  | 0.53.0 | `after`        | As `after`        |
| `waitSyncVersion.after`  | 0.53.0 | `afterVersion` | As `afterVersion` |
| `getWatchTogether.after` | 0.53.0 | `afterVersion` | As `afterVersion` |

------------------------------------------------------------------------
## API security schemes
Each is still taken where the spec lists it.

| Scheme         | Since  | Replacement   | Effect now                                                                                   |
|----------------|--------|---------------|----------------------------------------------------------------------------------------------|
| `deviceCookie` | 0.53.0 | `mediaCookie` | The device token in a cookie, taken by the image operations after any `mediaCookie` they get |

------------------------------------------------------------------------
## Replica columns
Sync schema 1 still holds each, computed from its replacement. A write a client
makes to one locally is replaced by the server's value on the next sync.

| Column                 | Since  | Replacement                  | Value now                                                                                                                                                         |
|------------------------|--------|------------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `item.kids_content`    | 0.41.0 | `item.audience`              | On a channel, 1 when `audience` is `everyone` or `kids`. On any other item, 1 when it is `kids` and 0 when it is `everyone` or `adults`. NULL where `audience` is |
| `station.account_id`   | 0.48.0 | `station.owner_id`           | `owner_id`, or `00000000-0000-7000-8000-000000000000` where it is NULL                                                                                            |
| `station.household_id` | 0.48.0 | `station.owner_household_id` | `owner_household_id`, or `00000000-0000-7000-8000-000000000000` where it is NULL                                                                                  |
| `playlist.account_id`  | 0.48.0 | `playlist.owner_id`          | `owner_id`, or `00000000-0000-7000-8000-000000000000` where it is NULL                                                                                            |

The replica's views read the replacements, so a local write to a deprecated
column changes what a profile sees only after that sync.

------------------------------------------------------------------------
## Replica views
Every snapshot of sync schema 1 still carries each, with its columns, over the
replica's own tables. Server writes to the tables they read reach the replica
as before, so each changes when it did.

| View                 | Since  | Replacement                                                                                                                | Answers now                                                                                                            |
|----------------------|--------|----------------------------------------------------------------------------------------------------------------------------|------------------------------------------------------------------------------------------------------------------------|
| `item_shown`         | 0.59.0 | `shown_metadata`                                                                                                           | As before, from `item_metadata` and `server_info`: the rows of `shown_metadata`, with `fetched_at` and `retry_at` NULL |
| `item_genre_shown`   | 0.59.0 | `shown_genre`                                                                                                              | As before, from `item_genre` and `server_info`: the rows of `shown_genre`                                              |
| `credit_shown`       | 0.59.0 | `credit`, while `server_info.metadata_source` is not `local` or `server_info.metadata_mode` is not `only`                  | As before, from `credit` and `server_info`                                                                             |
| `shown_credit`       | 0.64.0 | `credit`, while `server_info.metadata_source` is not `local` or `server_info.metadata_mode` is not `only`                  | As the table it was before 0.64.0, from `credit_shown`: its ids. No change names it                                    |
| `item_keyword_shown` | 0.59.0 | `shown_keyword`                                                                                                            | As before, from `item_keyword` and `server_info`: the rows of `shown_keyword`                                          |
| `metadata_setting`   | 0.59.0 | `server_info.metadata_source` and `server_info.metadata_mode`                                                              | As before, from `server_info`                                                                                          |
| `item_file`          | 0.59.0 | `edition` joined to `edition_file`                                                                                         | As before                                                                                                              |
| `profile_home_row`   | 0.59.0 | `home_row`, then each kind it lacks, enabled, in the order `next_up`, `on_now`, `occasion`, `recently_added`, `new_videos` | As before, from `account` and `home_row`                                                                               |
| `occasion_member`    | 0.59.0 | None; the client computes an occasion's members                                                                            | As before                                                                                                              |
| `music_artist`       | 0.59.0 | None; the client computes it                                                                                               | As before                                                                                                              |
| `music_album`        | 0.59.0 | None; the client computes it                                                                                               | As before                                                                                                              |
| `music_song`         | 0.59.0 | None; the client computes it                                                                                               | As before                                                                                                              |
| `playlist_row`       | 0.59.0 | None; the client computes its own play order                                                                               | As before; `profile_playlist` and `profile_station` read it and are not deprecated                                     |


------------------------------------------------------------------------
*End of Deprecations*
