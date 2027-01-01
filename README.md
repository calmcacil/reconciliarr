# Reconciliarr

Fix Jellyfin matches using Sonarr's TVDB IDs and Radarr's TMDB IDs. Optionally
add AniList IDs and artwork. Run it once or from your scheduler. No media mount
or background service is needed.

## Get started

1. Download the [latest release](https://github.com/calmcacil/reconciliarr/releases/latest)
   for Linux, macOS (`darwin`) or Windows. Choose `amd64` for Intel/AMD or
   `arm64` for Apple silicon and ARM64. Extract the archive.
2. Copy `reconciliarr.example.yml` to `reconciliarr.yml` in your working
   directory. Edit the URLs and remove any unused source. Keep at least one.
3. Set `JELLYFIN_API_KEY` and `SONARR_API_KEY` and/or `RADARR_API_KEY` in your
   environment. Use a Jellyfin server API key with access to all libraries.
   Jellyfin needs an enabled administrator with all folders visible.
4. Preview a library. Use its exact Jellyfin name. On Windows use
   `reconciliarr.exe` in place of `./reconciliarr`.

```sh
./reconciliarr --library Anime
```

Review the paths, old and new IDs, and affected children. **A wrong ID triggers
a full rematch**, replacing metadata and images and rebuilding secondary IDs.
This can change seasons and episodes. By default, a missing ID is filled without
a refresh; see [Refresh changed shows](#refresh-changed-shows).
Back up Jellyfin before applying. Avoid concurrent scans or edits.

```sh
./reconciliarr --library Anime --apply
./reconciliarr --library Anime
```

The second preview should show no further proposals for completed changes.
Sonarr and Radarr are read-only.

## Select what to reconcile

With no flags, preview everything. Use `--config home.yml` for a different
file. Repeat `--source` or `--library` to select several names. Combining
them selects only items in both sets. All configured sources must be readable
so duplicate claims are detected even outside the selection.

```sh
./reconciliarr --source radarr --library Movies --library 'Anime Movies'
```

Series match by directory; movies match by full filename. Paths must be
absolute, case-sensitive POSIX paths, even when running the CLI on Windows.
If Sonarr sees `/shows/Anime` and Jellyfin sees `/media/Anime`, put
`rewrite: {from: /shows, to: /media}` under that source beside `url`.
Paths outside the prefix are skipped. Give each instance a unique `name`.

## Optional AniList matching

Install the AniList plugin in Jellyfin. Add this block at the top level for
the libraries you want to enrich. Use your actual library names.

```yaml
anilist:
  libraries: [Anime, Anime Movies]
  artwork: prefer-anilist
```

Reconciliarr uses [AniBridge](https://github.com/anibridge/anibridge-mappings)
to fill missing IDs. To use a local snapshot instead of downloading one, add
`mapping_path: mappings.json.zst` under `anilist`, relative to the config file.
Existing IDs are preserved during enrichment. Ambiguous mappings are skipped.

Artwork defaults to `off`. `prefer-anilist` replaces available posters and
banners only after a new AniList ID is added and only when AniList is the first
enabled image provider. It does not re-download images for existing IDs.

## Refresh changed shows

With `--apply --refresh-changed-shows`, a verified missing-ID addition (for
example, a new AniList ID on a show) queues one Jellyfin refresh for that show;
preview accepts the flag but never queues. Movies are excluded, season ID writes
remain disabled (a verified season edit would refresh its parent show), and
Reconciliarr skips locked items and locked descendants before dispatch. Repeated
edits to one show are deduplicated; unchanged shows, failed or unverified
writes, and full rematches do not queue refreshes.

The generic provider refresh takes the place of separate `prefer-anilist`
downloads for these eligible shows, using the show's configured Jellyfin
metadata and image providers. `queued` means only that Jellyfin accepted the
request, not that metadata or artwork completed or was verified. A rejected or
ambiguous submission makes the run incomplete (exit `1`); rerunning does not
automatically resubmit a refresh when the ID is already correct.

## Read the result

- `0`: finished. Review `skipped` for locks, missing files or conflicting matches.
  Season ID writes and lock overrides remain disabled. `--override-lock`
  reports unsupported operations without unlocking items.
- `1`: incomplete. Some writes or refresh queues may have succeeded, and a
  failed or ambiguous refresh submission makes the run incomplete. Check
  Jellyfin and preview again before retrying. When a selected library uses
  AniList enrichment and the AniBridge snapshot cannot load, `--apply` stops
  before planning or any edits, including primary repairs. Preview still reports
  possible primary repairs and exits 1. Runs without an enriched selected
  library do not load the snapshot.
- `2`: check your config, environment variables, source and library names.

`verified` means the change was read back. `unattempted` means the run stopped
before reaching it. Keep reports private because they include media paths.
Use `--help` for all flags or `--version` for the installed version.

## Build and images

To build the CLI from source, install the Go version in `go.mod` and run
`make build`. The executable is `bin/reconciliarr`.

Stable releases publish images for `linux/amd64` and `linux/arm64` to GitHub
Container Registry. Use a major tag such as `v1` to follow stable 1.x releases
without upgrading to 2.x. There is no `latest` tag.

```sh
docker pull ghcr.io/calmcacil/reconciliarr:v1
```

Use an exact version tag such as `1.2.0` to select a specific release, or use
the digest from the release notes for an immutable pin. On first use, confirm
the GHCR package visibility is public if a pull is denied.

To build a static local image with HTTPS CA roots from the included
`Containerfile`:

```sh
podman build -t localhost/reconciliarr:local -f Containerfile .
```

The image reads `/config/reconciliarr.yml` and API keys from the environment.
Mount the config read-only and preview before enabling writes:

```sh
podman run --rm --pull=never \
  --env-file reconciliarr.env \
  --volume "$PWD/reconciliarr.yml:/config/reconciliarr.yml:ro" \
  localhost/reconciliarr:local --config /config/reconciliarr.yml
```

Add `--apply` only after reviewing the preview. The image exposes no ports and
needs no media mount.
