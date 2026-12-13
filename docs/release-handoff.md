# Reconciliarr release handoff

The [verification summary](verification.md) covers the 1.0 candidate. The CLI was
exercised against isolated applications. The separate live verification used
Jellyfin directly. Keep these results distinct in release communications.

1. Keep raw logs, private specs, paths and library details out of Git and release
   notes. Update the displayed version and Jellyfin client version together. Write
   `docs/releases/vX.Y.Z.md` and check the README and example against `--help`.
2. Run `make check` and `bash scripts/package.sh vX.Y.Z` from the repository
   root on Linux. Extract the host archive and run its `--version` and `--help`.
   For changed behavior follow [isolated verification](validation.md).
3. Open a pull request against `main`. Keep it up to date, resolve review
   threads and wait for `quality` and `PR title` before merging. Confirm CI
   and CodeQL passed on the merged SHA.
4. With release approval, push an annotated `vX.Y.Z` tag on that exact commit.
   `Publish binaries` checks ancestry and version, builds six archives and
   publishes a GitHub Release with SHA-256 checksums. Verify the remote tag,
   downloaded checksums and host executable. Never move a published tag.
5. If publishing stops, inspect the run and existing release assets before
   retrying. Correct source changes in a new version.

Dependabot handles weekly updates for Go modules and GitHub Actions, plus
security updates. Renovate is disabled for this repository. Tag publication
uses the workflow token; no Release Please app credentials are required.
