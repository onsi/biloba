# Biloba test targets. See the biloba-testing skill (.claude/skills/biloba-testing/SKILL.md) for
# details and guidance on when to reach for each.
#
# The Ginkgo runs are named plans in .ginkgo/plans.jsonc. `$(PLAN)NAME` builds the ginkgo CLI at
# go.mod's version into .bin (no global install needed; a built binary rather than `go run`, so a
# signal reaches ginkgo itself) and runs the plan, scaled to this machine. CI runs the same plans.

# The plans are sized for 40 cores. TEST_PROCS sets the total procs instead (`make test
# TEST_PROCS=8`); unset, -plan-proc-scale=fit shrinks them to this machine's cores.
# GINKGO_FLAGS narrows a run: `make test GINKGO_FLAGS='--focus=billing'`.
PLAN_SCALE = $(if $(TEST_PROCS),max-procs:$(TEST_PROCS),fit)
PLAN = go build -o .bin/ginkgo github.com/onsi/ginkgo/v2/ginkgo && .bin/ginkgo -plan-proc-scale=$(PLAN_SCALE) $(GINKGO_FLAGS) -plan=
# For plans whose procs are part of what they test (stress): fit only, never TEST_PROCS.
PLAN_FIT = go build -o .bin/ginkgo github.com/onsi/ginkgo/v2/ginkgo && .bin/ginkgo -plan-proc-scale=fit $(GINKGO_FLAGS) -plan=
BILOBA_VERSION := $(shell sed -n 's/^const BILOBA_VERSION = "\([^"]*\)"/\1/p' biloba.go)

.PHONY: test test-no-browser test-all stress-test update-chrome driver-test driver-parity driver-e2e check-plugins check-release npm-pack packaging-check sync-plugin-versions deps deps-check deps-update deps-audit

## check-plugins: validate plugin manifests, versions, namespaces, skill names, and client separation.
check-plugins:
	./scripts/check-plugins.sh

## sync-plugin-versions: release-tool hook; copy BILOBA_VERSION into plugin and npm manifests.
## The Release workflow runs this after bumping BILOBA_VERSION and before creating the release commit.
sync-plugin-versions:
	./scripts/sync-plugin-versions.sh

## check-release: verify npm/package metadata and the optional TAG (for example TAG=v0.15.4).
check-release:
	node ./scripts/check-npm-release.mjs "$(TAG)"

## npm-pack: build the TS client and the five bilobad binaries, stage all six npm packages under
## .release/npm (see scripts/prepare-npm-packages.mjs), and pack real tarballs into
## .release/tarballs - a CI packaging check installs these, so this is not a dry run.
npm-pack: check-release
	cd typescript && pnpm install --frozen-lockfile && pnpm build
	./scripts/build-bilobad.sh "$(BILOBA_VERSION)" .release/bin
	node ./scripts/prepare-npm-packages.mjs .release/bin
	rm -rf .release/tarballs
	mkdir -p .release/tarballs
	for package in .release/npm/*/; do \
		npm pack "$$package" --pack-destination "$(CURDIR)/.release/tarballs" || exit 1; \
	done

## packaging-check: `make npm-pack`, then install the tarballs into an empty project the way a user
## would (`npm install -D`, `npx biloba install-chrome`) and run one Vitest spec against a real page.
## VITEST picks the vitest to install (default vitest@latest).  See scripts/packaging-check.sh.
## CI runs this, and the Release workflow runs CI first.
packaging-check: npm-pack
	./scripts/packaging-check.sh "$(or $(VITEST),vitest@latest)"

## test: standard headless (chrome-headless-shell) suite - parallel + randomized. The `test` plan runs
## the browser suite at 9/10 of the procs and every other suite beside it at the rest. Your default.
test:
	@$(PLAN)test

## test-no-browser: the root and engine specs that never touch a browser. Starts no Chrome (and
## installs none), so it is the fast loop and works without Chrome; CI runs it with Chrome unreachable.
test-no-browser:
	@$(PLAN)no-browser

## test-all: both fidelity lanes CI runs - the default headless-shell lane, then the full ("new")
## headless google-chrome lane. Run before changes that touch tab/Chrome lifecycle. The second lane skips the
## engine and bilobad suites: they run chrome-headless-shell whatever BILOBA_TEST_HIGH_FIDELITY says.
test-all:
	@$(PLAN)test
	@$(PLAN)high-fidelity

## driver-test: Go driver packages and TypeScript unit coverage.
## Deliberately does NOT regenerate anything: `go generate ./engine` here would silently repair the
## engine/biloba.js drift the engine suite exists to catch, and `go generate ./protocol` would do the
## same for the generated types.  Both are guarded by specs instead (engine_test.go's drift spec and
## protocol/generated_test.go), which compare what is on disk against what the generator renders -
## so they are right on a dirty working tree too.  Run the generators yourself after editing
## biloba.js or the protocol wire structs.
driver-test: check-release
	cd typescript && pnpm install --frozen-lockfile && pnpm test && pnpm typecheck && pnpm build
	@$(PLAN)driver

## driver-parity: run the shared Go/TypeScript behavior contract against the same fixture.
## bilobad resolves Chrome itself (same search as the Go suite), so this needs no browser env var.
## The TypeScript half fails rather than skips when it is misconfigured - see parity.test.ts.
## BILOBA_TEST_HIGH_FIDELITY=true runs both halves in full headless Chrome; CI runs it both ways.
driver-parity:
	mkdir -p .bin
	go build -o .bin/bilobad ./cmd/bilobad
	@$(PLAN)parity
	cd typescript && pnpm install --frozen-lockfile && BILOBA_DAEMON_EXECUTABLE="$(CURDIR)/.bin/bilobad" pnpm test:parity

## driver-e2e: the topology itself - three vitest worker processes, one bilobad each, dealt across two
## shared Chromes (two workers share one).  Every other suite approximates this from inside one
## process; this one does not.
## The suite's rendezvous barriers double as the proof that the workers really are concurrent: run
## the files serially and they time out rather than passing vacuously.
driver-e2e:
	mkdir -p .bin
	go build -o .bin/bilobad ./cmd/bilobad
	cd typescript && pnpm install --frozen-lockfile && BILOBA_DAEMON_EXECUTABLE="$(CURDIR)/.bin/bilobad" pnpm test:e2e

## update-chrome: pull the latest stable chrome-headless-shell into the puppeteer cache
## (~/.cache/puppeteer), one of the cache roots Biloba searches - it picks the newest version found
## across all of them - so `make test` exercises the same Chrome CI auto-installs. Biloba reuses any
## cached binary rather than phoning home each run (offline-friendly + fast), so a stale local cache
## can hide a breakage that CI - which always tracks latest - catches. Run this periodically (or
## when CI goes red on a Chrome bump) to resync. The chrome-tracking workflow is the canonical
## "latest is green" signal.
update-chrome:
	npx -y @puppeteer/browsers install chrome-headless-shell@stable --path "$$HOME/.cache/puppeteer"

## stress-test: flake hunt - 6 procs under moderate CPU/IO load, 41 runs, generous total budget
## so a wedge surfaces as a TIMEDOUT (with a goroutine dump) rather than a false budget-exhaustion.
## Slow; run periodically or when you suspect a change might be flaky. Needs `stress` (brew install stress).
## Cleanup reaps stress's worker children (pkill -P) before the launcher - SIGTERMing only the launcher
## orphans the --cpu/--io workers to init, where they peg the CPU until their own --timeout fires.
stress-test:
	@command -v stress >/dev/null || { echo "stress not found - install with: brew install stress"; exit 1; }
	stress --cpu 4 --io 1 --timeout 2700s & \
	stress_pid=$$!; \
	$(PLAN_FIT)stress ; \
	status=$$?; \
	pkill -P $$stress_pid 2>/dev/null; kill $$stress_pid 2>/dev/null; \
	exit $$status

## deps-check: read-only report on what needs attention: newer direct Go dependencies, the go directive
## against 1.N.0, the first patch of the oldest supported Go minor, govulncheck, GitHub Actions behind
## their latest major, and outdated or vulnerable pnpm packages. Exits non-zero if anything needs
## attention. Needs network.
deps-check:
	./scripts/deps.sh check

## deps-update: set the go directive, update Go modules, pnpm packages and GitHub Actions.
## Never commits, tests or pushes; review the diff. Exclusions live in scripts/deps.sh.
deps-update:
	./scripts/deps.sh update

## deps: the weekly refresh - deps-update, then deps-check, then the full gates. Does not commit or push.
deps:
	./scripts/deps.sh all

## deps-audit: exits non-zero unless everything that differs from BASE (default origin/master), committed or not,
## is nothing but dependency versions. Run it after committing the refresh.
deps-audit:
	./scripts/deps.sh audit $(BASE)
