# 1.0 verification

The release candidate ran against isolated Jellyfin, Sonarr and Radarr
instances using generated media. These are observed results, not sample logs.

| Operation | Result |
| --- | --- |
| Preview and apply | Missing series and movie IDs were filled without a refresh. |
| Wrong IDs | Both rematches replaced metadata and images. Episode watch state survived. |
| AniList | Verified new IDs, posters and banners. Ambiguous seasons were skipped. |
| Repeat preview | No further changes proposed for completed items. |
| Conflicts | Duplicate claims, locked children and path prefix mismatches blocked edits. |
| Interrupted write | The command reported uncertainty, stopped new writes and allowed a fresh preview. |
| Changed inventory | A concurrent edit caused a skip. An unreachable source blocked writes. |

A separate live verification used Jellyfin directly. Corrected IDs and changed
posters were confirmed by read-back. Item paths, lock flags and recorded watch
state were preserved. This was not a production CLI run.

Season writes and lock overrides remain disabled. See the [isolated verification
guide](validation.md) to reproduce the checks with disposable libraries.
