# Releasing Biloba

A release is one GitHub Actions run: **Actions → Release → Run workflow → bump: patch | minor**,
from `master`. From the command line:

```bash
gh workflow run release.yml -f bump=patch   # or -f bump=minor
```

The run:

1. Runs the whole test workflow (`test.yml`, including the npm packaging check). Nothing else
   happens unless it passes.
2. Runs `scripts/release.sh`, which
   - computes the next version from `BILOBA_VERSION` in `biloba.go`,
   - renames `## Unreleased` in `CHANGELOG.md` to `## X.Y.Z` (dropping empty `###` subsections) and
     puts a fresh, empty `## Unreleased` above it,
   - writes `BILOBA_VERSION` and runs `make sync-plugin-versions check-plugins check-release`,
   - commits `vX.Y.Z` as `github-actions[bot]`, tags it `vX.Y.Z`, and pushes the commit and the tag
     together (`git push --atomic`, fast-forward only),
   - builds `bilobad` for darwin/linux × amd64/arm64 and windows/amd64 and creates the GitHub
     release `vX.Y.Z` with `bilobad_X.Y.Z_<os>_<arch>.tar.gz` archives (the Windows one holds
     `bilobad.exe`) and `SHA256SUMS` attached. The release notes are the body of `## X.Y.Z`,
   - publishes `biloba-darwin-arm64`, `biloba-darwin-x64`, `biloba-linux-arm64`,
     `biloba-linux-x64`, `biloba-win32-x64`, then `biloba` to npm, using trusted publishing (no npm
     token; npm adds provenance).

The Go module is released by the `vX.Y.Z` tag. There is no other release tooling.

## The changelog

`CHANGELOG.md` starts with an `## Unreleased` section:

```markdown
## Unreleased

### Features

### Fixes

## 0.15.4
...
```

Add an entry under `## Unreleased` with each user-facing change. Never edit a released section.

If `## Unreleased` has no entries (only blank lines and `###` headings), the release stops before
changing anything.

## One-time npm setup

`biloba` already exists on npm. The platform packages need to exist before a trusted publisher
can be attached to them, so claim each name once with a `0.0.0` placeholder, logged in to npm as a
maintainer:

```bash
for name in biloba-darwin-arm64 biloba-darwin-x64 biloba-linux-arm64 biloba-linux-x64; do
  dir=$(mktemp -d)
  cat >"$dir/package.json" <<EOF
{
  "name": "$name",
  "version": "0.0.0",
  "description": "Platform binary for biloba; install biloba instead.",
  "license": "MIT",
  "repository": {"type": "git", "url": "git+https://github.com/onsi/biloba.git"}
}
EOF
  (cd "$dir" && npm publish --access public)
done
```

`biloba`'s `optionalDependencies` pin exact versions, so nothing ever installs `0.0.0`.

`biloba-win32-x64` is already claimed the same way. The release publishes it, so it needs only the
two settings below, and they must be in place before the first release that includes it.

`biloba-win32-arm64` is not published and `biloba` doesn't depend on it. npm replaced our placeholder
with its own `0.0.1-security` holding package on 2026-09-23, so shipping Windows on arm64 would mean
asking npm support for the name first.

Then, for each of the six packages (`biloba`, the four above, and `biloba-win32-x64`), on
npmjs.com → the package → **Settings**:

1. **Trusted Publisher** → GitHub Actions: organization or user `onsi`, repository `biloba`,
   workflow filename `release.yml`, environment left blank. Check **Allow `npm publish`**: without
   it the publisher can only `npm stage publish`, and `release.sh` publishes directly.
2. **Publishing access** → "Require two-factor authentication and disallow tokens".

Trusted publishing needs npm 11.5.1 or later; the workflow uses Node 24, which ships it.

## If a release fails

Open the failed run and click **Re-run failed jobs**. A re-run checks out the same commit as the
first attempt and computes the same version. It resumes based on what already exists:

| Where it failed | What a re-run does |
|---|---|
| Tests, or before the push | Nothing reached GitHub. The re-run starts over. |
| The push (master moved during the run) | The re-run fails the same way. Start a new run from the current master. |
| After the push (the tag `vX.Y.Z` is on GitHub) | The re-run builds from the tag instead of making a new commit. |
| Creating the GitHub release | The release is created, or its assets are replaced if it already exists. |
| Part-way through npm | Packages already published at `X.Y.Z` are skipped; the rest are published. |

The commit and the tag are pushed together, so the tag being on GitHub means the release commit is
on master too.

Before publishing `biloba`, the script waits (up to 30 minutes) for npm's registry to actually
serve each platform package, so `biloba`'s exact-version optional dependencies resolve as soon as
`biloba` itself is visible. npm sometimes holds a freshly-published package server-side for a few
minutes ("your package is being processed") on top of the usual registry lag, so this wait can be
the slow part of a run. If it times out, re-running resumes cleanly: already-published platform
packages are skipped, the wait runs again, and `biloba` publishes once they resolve.

Running the workflow again after a successful release changes nothing: it finds an empty
`## Unreleased` and fails with "nothing to release".

## Trying the release script locally

`BILOBA_RELEASE_DRY_RUN=1 scripts/release.sh patch` does the whole release locally — the commit and
tag, the archives in `.release/github`, the npm packages in `.release/npm` — then skips the push and
the GitHub release and runs `npm publish --dry-run`. It still checks `origin` for an existing tag,
so run it in a throwaway clone whose `origin` is a local bare repository, not in your working copy.

`make packaging-check` packs the npm packages, installs them into an empty project, and runs a Vitest
spec against them, as CI does. `make packaging-check VITEST=vitest@3` picks the Vitest version.

## Maintaining dependencies

Once a week, run `make deps`, review the diff, commit, and push when green. `scripts/deps.sh` (its
top holds the exclusion lists, each entry with a reason) does the work:

- `make deps-check` is a read-only report that exits non-zero if anything needs attention: direct Go
  dependencies with newer versions, the `go` directive, `govulncheck`, GitHub Actions whose major
  version is behind the latest (needs an authenticated `gh`; see `DEPS_SKIP_ACTIONS` below), and outdated or
  vulnerable pnpm packages in `typescript/` (`pnpm outdated`, `pnpm audit`).
- `make deps-update` sets the `go` directive to `1.N.0`, runs `go get -u ./... && go get -u -t ./... && go mod tidy`,
  runs `pnpm update --latest` (keeping `pnpm-lock.yaml` committed) and bumps each action's `@vN` to its
  latest major. If a Go dependency needs more than `go 1.N.0`, it restores `go.mod` and `go.sum` and
  reports the offenders. It never commits, tests or pushes.
- `make deps` runs `deps-update`, `deps-check`, then the full gates (`make test-all driver-test
  driver-parity driver-e2e packaging-check check-plugins`).
- `make deps-audit` is run after committing the refresh. It lists every file that differs from
  `origin/master` (`BASE=<ref>` picks another base), committed or not, and exits non-zero unless the
  change is nothing but dependency versions: `go.mod` and `go.sum`, the refs of pinned actions in the
  workflows, lines added to `CHANGELOG.md`, the dependency versions in `typescript/package.json` and
  `typescript/pnpm-lock.yaml`. Its exit status decides whether the refresh may go to master without the owner.

There is one exit-code contract.  `make deps` runs `scripts/deps.sh all`: update (a failure stops the run), then check, then the gates, and it always shows the check and gate results.  It exits non-zero if any of the three failed, so a zero exit means everything passed.  A lookup that fails never reads as clean: a missing or unauthenticated `gh`, a `gh api` failure such as a rate limit, a latest release tag that is not `vN`, or `govulncheck` failing to run are all reported as needing attention.  `DEPS_SKIP_ACTIONS=1` skips the GitHub Actions section on purpose, with a note.

Modules held in `HELD` in `scripts/deps.sh` (and packages held in `JS_EXCLUDE`), and the "can drop the hold" reports, need a decision each week: keep the hold, or drop it and update. So does a "can move the hold" report, which names the newest release that fits `go 1.N.0` when the latest doesn't: keep the hold, or raise its version in `HELD`.

The support rule: Go supports its two newest releases, and the `go` directive is always the first
patch of the older one (`go 1.26.0` while 1.27 and 1.26 are supported), because consumers on an older
patch than the directive can't use the module. A dependency whose latest release needs anything
newer, whether a later patch or a newer minor, is held in `HELD` rather than followed.
Chrome is not pinned in the repository: `chrome-tracking.yml` runs the suite daily against the
newest Chrome and `chromedp-tracking.yml` against the newest chromedp and cdproto, so `deps-update`
leaves Chrome alone. `@types/node` is held to the Node major CI builds on.
