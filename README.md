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
This can change seasons and episodes. A missing ID is filled without a refresh.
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

## Read the result

- `0`: finished. Review `skipped` for locks, missing files or conflicting matches.
  Season ID writes and lock overrides are disabled in 1.0. `--override-lock`
  reports unsupported operations without unlocking items.
- `1`: incomplete. Some writes may have succeeded. Check Jellyfin and preview
  again before retrying. A mapping failure still allows primary repairs.
- `2`: check your config, environment variables, source and library names.

`verified` means the change was read back. `unattempted` means the run stopped
before reaching it. Keep reports private because they include media paths.
Use `--help` for all flags or `--version` for the installed version.

To build from source, install the Go version in `go.mod` and run `make build`.
The executable is `bin/reconciliarr`.
