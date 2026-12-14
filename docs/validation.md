# Isolated verification

These are operator steps, not completed server observations. Use recoverable
libraries on isolated real applications, with the exact API permissions and
versions you intend to use. Set `isolated.yml` as in the README. Substitute the
actual source and library names. Keep an untouched copy of the isolated data.

## Inventory and selection (1-8)

```sh
./bin/reconciliarr --config isolated.yml
./bin/reconciliarr --config isolated.yml --source sonarr --source radarr --library Anime --library 'Anime Movies'
./bin/reconciliarr --config isolated.yml --source sonarr --library 'Anime Movies'
./bin/reconciliarr --config isolated.yml --library nonexistent
```

Expect exit 0 for valid selections and 2 for incompatible or unknown names.
Check server access logs for GETs and optional exact search POSTs only. Omit
`anilist` and check for no mapping request. Compare a Sonarr series `path`
and a Radarr `movieFile.path` or `relativePath` with the paths in Jellyfin's
item editor. Try source `rewrite: {from: /shows, to: /media}` with both
`/shows` and `/shows-old` in Arr. Include an unmonitored record and a movie
without a file. Point two differently named source entries at the same isolated
Arr instance, filter to just one and confirm duplicate claims still block edits.
Remove that duplicate entry before continuing.

## Primary repair and locks (9-10)

Keep only a missing-ID series in the selected library. In Jellyfin, record
item ID, path, display order, ratings, tags, cast, provider IDs, locks and
image tags from `GET /Items/{id}`. Check watch state for each user and record
the same fields for descendants from recursive `GET /Items?ParentId={id}`
with provider, path and lock fields. Preserve these observations privately.

```sh
./bin/reconciliarr --config isolated.yml --source sonarr --library Anime
./bin/reconciliarr --config isolated.yml --source sonarr --library Anime --apply
./bin/reconciliarr --config isolated.yml --source sonarr --library Anime
```

Compare the same reads. Only the missing ID should change (apart from revision
and timestamps). There should be no refresh request and no second proposal.
Repeat for a movie using `--source radarr --library 'Anime Movies'`.

On a separate disposable item with a wrong primary ID, lock one child field.
Preview both normally and with `--override-lock`. Both must skip, the latter
explicitly reporting unsupported preservation. Check all original locks. On an
unlocked disposable tree, check the exact provider result, affected descendants
and displaced IDs in preview. Run the same scoped apply sequence. Inspect
metadata and image replacement, rebuilt and removed IDs, parent and child
identity, locks and every user's watch state. Repeat observations after a
normal Jellyfin refresh. No old secondary IDs should be restored by the CLI.

## AniList and artwork (11-14)

Enable `anilist` for `Anime` and `Anime Movies`. Use the release or a known
local `mapping_path`. Compare the reported SHA-256 to `sha256sum` on the file.
Inspect a reciprocal TVDB mapping, an offset with and without TMDB evidence,
competing cuts and a TMDB movie. Check
a conflicting TMDB ID, an existing mismatched AniList ID and two owners of
the same ID. A missing primary and dependent addition should both appear in
preview. Verify that primary read-back occurs before enrichment.

Check a special, a split season and a mapped numbered season. The CLI must skip
season writes. To establish future capability, use a disposable season and
check `GET /Items/{id}/MetadataEditor` for AniList. On an isolated server
that exposes the key, save it in the editor, reload the item, refresh normally,
and check both `ProviderIds` and `GET /Items/{id}/RemoteImages?providerName=AniList`.
Record server and plugin versions and returned images before considering support.

Use different missing-ID items for `artwork: off`, `prefer-anilist` with
AniList first, another fetcher first, and no remote image available. Compare
Primary and Banner tags, other images, and metadata before and after. Only
available prioritized replacements should change. Repeat the preview to confirm
no download proposal on unchanged items.

## Failures and recovery (15-17)

- Use a missing `mapping_path` with an independently repairable primary. Preview
  must report the primary proposal and skipped enrichment and exit 1. Apply must
  stop before planning with exit 1, report no verified writes and make no
  primary or enrichment edits. Confirm a selection without an enriched library
  still succeeds without loading the mapping.
- Point one source at an unused loopback port. Even when filtering to the other
  source, expect exit 1 and no writes. Restore the address.
- During a longer isolated apply, change a later record in its source or the
  Jellyfin editor after inventory. Confirm a drift skip and no dependent edit.
- Interrupt a scoped apply with Ctrl-C. Compare server logs, verified changes,
  any unresolved item and outstanding counts. Expect nonzero exit and no new
  writes. After inspection, repeat preview to see only remaining differences.
  Never replay an uncertain POST manually.
