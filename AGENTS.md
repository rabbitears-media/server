@./README.md
@./docs/profile-visibility.md
@./docs/memory.md

- `server/` and `web/` each own their ecosystem's tooling.
- Only write succinct comments where necessary to explain intent, invariants and
  side effects when those are non-obvious and cannot be easily inferred through
  analysis of the code.
- Server architecture is service-oriented: domain models, services, HTTP
  handlers in separate packages. Every domain model gets a migration, a
  repository, and full CRUD in the REST API by default (the exceptions are
  listed in docs/memory.md).
- Schema rules:
  - PKs are UUIDv7; `uid.ID` in Go, 16-byte BLOBs in SQLite, lowercase strings
    in the API.
  - Tables carry `created_at` and `modified_at` (Unix ms set in Go), except
    join and child tables, and `watch_state`, `playlist_progress`,
    `collection_progress` and `show_progress`, which record a profile's
    progress as of the client's `changed_at`.
  - Unless the data wouldn't reasonably have a user-actor, tables carry FKs for
    `created_by` and `modified_by`.
  - Store temporal values as UTC instants; convert to local time in the view.
  - Model relationally; no JSON columns.
- SemVer for the server, API, and sync schema:
  - Major for breaks & drops, minor for adds, patch for fixes.
  - This is the `info.version` attribute.
- Client/server compatibility:
  - Add only. Nothing existing changes type or meaning, becomes required, or
    has its name reused. A changed meaning is a new field plus
    `deprecated: true` on the old one, which stays, derived from the new one,
    with an `x-deprecated-reason` in the spec and a row in
    `docs/deprecations.md`.
  - Readers tolerate. Unknown fields, tables, columns and enum values are
    ignored or read as unknown. An absent optional field means its documented
    default.
  - Writers do not assume. A new request field is optional with a default;
    validation of an existing request is never tightened; absent on a save
    means unchanged; a client sends something new only to a server that
    advertises it.
  - Features are gated by detection. A new response field is detected by
    presence. A new endpoint, parameter or sendable value gets a name in
    `Health.features`, listed with the release that introduced it in
    `server/internal/httpapi/features.go`. A gated feature is hidden or
    degraded, never an error.
  - Failures stay local. A client that cannot read one field takes its
    default, turns that feature off, and reports the failure to the server; it
    never fails launch or sign-in.
  - Deprecation ends only by raising a floor. Client floors are
    `info.x-client-floors` in `server/api/openapi.yaml`, keyed by client name,
    in server versions; each client holds the oldest server it supports. Below
    a floor the user sees an explicit "needs an update" message. That is the
    only version comparison.
  - `make -C server compat` fails, against the previous release's spec, on a
    newly required property, parameter or request body; a changed type,
    format or `$ref` in a request or response; and a removed operation,
    parameter, property or enum value, unless it was deprecated and a floor
    rises in the same change. A removed 2xx response or response content type
    fails even when a floor rises.
  - The same check fails when a replica table, view or column in the previous
    release's `server/internal/replica/shape.txt` is gone or changes kind,
    type or key position, unless a floor rises in the same change. Only a
    table may change kind: into a view with the same columns and types that
    `deprecated` in `server/internal/replica/views.go` holds. Regenerate the
    file with `go test ./internal/replica -run TestShapeFileIsCurrent
    -update`.
  - The spec's `device` security scheme defines the client names and the
    headers that carry them.
- Don't assume or guess about the display or logic of a client, check it;
  particularly when it comes to a question of parity. If you're unsure, ask.
- Changelog entries (`changelog-*.json`):
  - Each is one plain sentence of at most 80 characters saying what a user or
    client developer now sees or can do; leave out how it works, why, what it
    replaced, and exceptions.
  - A date holds at most 12, the most important first.
  - `web/packages/core/src/changelog.test.ts` enforces both limits.
