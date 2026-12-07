#!/usr/bin/env bash
# Dependency maintenance. Run through the Makefile: `make deps-check`, `make deps-update`, `make deps`.
#
#   check   read-only report; exits non-zero if anything needs attention
#   update  rewrite go directives, Go modules, extras and GitHub Actions; never commits, tests or pushes
#   gates   run the gate command below
#   all     update, then check, then gates
#
# The top of this file is this repository's configuration. Everything below the marker line is the
# shared core, kept identical across ginkgo, gomega and biloba.

set -uo pipefail

# ============================== CONFIG (per repository) ==============================

# Go modules that deps-update must not move, as "module|reason". The version in go.mod is kept and
# deps-check does not report it. Empty: chromedp and cdproto are deliberately NOT listed, because
# chromedp-tracking.yml already tests the newest of them daily and Biloba is meant to follow them.
GO_EXCLUDE=()

# GitHub Actions that deps-update must not move, as "owner/repo|reason".
ACTION_EXCLUDE=()

# Extra checks and updates, each backed by extra_check_<name> and extra_update_<name> below.
EXTRAS=(js)

# What `make deps` runs after update and check. Chrome is not pinned anywhere in the repository (the
# chrome-tracking.yml and chromedp-tracking.yml workflows follow it), so there is nothing to exclude.
GATE_CMD=(make test-all driver-test driver-parity driver-e2e packaging-check check-plugins)

# --- the js extra: pnpm packages ---
# Package directories (relative to the root) managed with pnpm. A package.json elsewhere with no
# dependencies is reported as having nothing to manage (scripts/packaging-check/package.json).
JS_DIRS=(typescript)
# Packages deps-update must not move to latest, as "name|major|reason". The name is held to that
# major (newest release within it is allowed); deps-check does not report newer majors.
JS_EXCLUDE=(
  "@types/node|22|tracks the Node the project builds on (CI builds on Node 22; engines is >=20)"
)

js_pkg_dirs() {
  local f
  while IFS= read -r f; do
    local d; d=$(dirname "$f"); d=${d#./}
    if [ -f "$d/pnpm-lock.yaml" ]; then echo "$d"
    elif node -e 'const p=require(process.argv[1]);process.exit(Object.keys({...p.dependencies,...p.devDependencies}).length?1:0)' "$ROOT/$f"; then
      note "$d/package.json has no dependencies; nothing to manage" >&2
    else
      echo "!$d/package.json has dependencies but no pnpm-lock.yaml"
    fi
  done < <(cd "$ROOT" && find . -name package.json -not -path '*/node_modules/*' -not -path './.release/*' | sort)
}

js_excluded_name() { local e; for e in "${JS_EXCLUDE[@]}"; do [ "${e%%|*}" = "$1" ] && return 0; done; return 1; }
js_excluded_major() { local e r; for e in "${JS_EXCLUDE[@]}"; do [ "${e%%|*}" = "$1" ] && { r=${e#*|}; echo "${r%%|*}"; return; }; done; }

extra_check_js() {
  local d
  for d in $(js_pkg_dirs | tr ' ' '\001'); do
    d=$(echo "$d" | tr '\001' ' ')
    case $d in '!'*) problem "${d#!}"; continue;; esac
    section "JS dependencies: $d"
    local out
    out=$(cd "$ROOT/$d" && pnpm outdated --format json 2>/dev/null)
    local rows
    rows=$(printf '%s' "${out:-{\}}" | node -e '
      const o = JSON.parse(require("fs").readFileSync(0, "utf8") || "{}");
      for (const [n, v] of Object.entries(o)) console.log([n, v.wanted, v.latest].join(" "));')
    local n cur lat major any=0
    while read -r n cur lat; do
      [ -z "$n" ] && continue
      if js_excluded_name "$n"; then
        major=$(js_excluded_major "$n")
        lat=$(cd "$ROOT/$d" && npm view "$n@$major" version 2>/dev/null | tail -1 | awk '{print $NF}' | tr -d "'")
        [ "$lat" = "$cur" ] || [ -z "$lat" ] && continue
      fi
      echo "  $n $cur -> $lat"; any=1
    done <<<"$rows"
    [ "$any" = 1 ] && problem "$d has outdated packages" || echo "  all current"
    echo "-- pnpm audit"
    (cd "$ROOT/$d" && pnpm audit) || problem "pnpm audit reports vulnerabilities in $d"
  done
}

extra_update_js() {
  local d e n
  for d in $(js_pkg_dirs | tr ' ' '\001'); do
    d=$(echo "$d" | tr '\001' ' ')
    case $d in '!'*) problem "${d#!}"; continue;; esac
    section "Updating JS dependencies: $d"
    local skip=()
    for e in "${JS_EXCLUDE[@]}"; do
      n=${e%%|*}; skip+=("!$n")
      echo "  holding $n to major $(js_excluded_major "$n"): ${e##*|}"
    done
    (cd "$ROOT/$d" && pnpm update --latest "${skip[@]}") || problem "pnpm update failed in $d"
    for e in "${JS_EXCLUDE[@]}"; do
      n=${e%%|*}
      # pnpm will not move an exact pin to a newer release in the major by itself, so name the version.
      local v; v=$(cd "$ROOT/$d" && npm view "$n@$(js_excluded_major "$n")" version 2>/dev/null | tail -1 | awk '{print $NF}' | tr -d "'")
      [ -n "$v" ] && { (cd "$ROOT/$d" && pnpm add -D --save-exact "$n@$v") || problem "pnpm add $n@$v failed in $d"; }
    done
  done
}

# ---- shared core: keep identical across ginkgo, gomega, biloba ----

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
FAILED=0
section() { printf '\n== %s ==\n' "$*"; }
note() { echo "  note: $*"; }
problem() { echo "  NEEDS ATTENTION: $*"; FAILED=1; }

go_modules() { (cd "$ROOT" && find . -name go.mod -not -path '*/node_modules/*' | sort | while read -r f; do dirname "$f"; done); }
go_excluded() { local e; for e in "${GO_EXCLUDE[@]}"; do [ "${e%%|*}" = "$1" ] && return 0; done; return 1; }

# Prints "<newest> <oldest>" supported Go minor versions, e.g. "1.27 1.26".
supported_go() {
  local dir; dir=$(mktemp -d)
  cat >"$dir/supported.go" <<'GOEOF'
//go:build ignore

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
)

func main() {
	resp, err := http.Get("https://go.dev/dl/?mode=json")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	var releases []struct{ Version string }
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	seen := map[int]bool{}
	var minors []int
	for _, r := range releases {
		parts := strings.Split(strings.TrimPrefix(r.Version, "go"), ".")
		if len(parts) < 2 || parts[0] != "1" {
			continue
		}
		if m, err := strconv.Atoi(parts[1]); err == nil && !seen[m] {
			seen[m] = true
			minors = append(minors, m)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(minors)))
	if len(minors) < 2 {
		fmt.Fprintln(os.Stderr, "fewer than two supported Go releases found")
		os.Exit(1)
	}
	fmt.Printf("1.%d 1.%d\n", minors[0], minors[1])
}
GOEOF
  (cd "$dir" && go run supported.go)
  local rc=$?; rm -rf "$dir"; return $rc
}

oldest_supported_directive() {
  local s; s=$(supported_go) || return 1
  echo "$(echo "$s" | cut -d' ' -f2).0"
}

action_refs() { # unique "owner/repo vN" for every external action in the workflows
  grep -rhoE 'uses:[[:space:]]*[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@v[0-9]+' "$ROOT/.github/workflows" 2>/dev/null |
    sed -E 's/uses:[[:space:]]*//; s/@v/ /' | sort -u
}
action_excluded() { local e; for e in "${ACTION_EXCLUDE[@]}"; do [ "${e%%|*}" = "$1" ] && return 0; done; return 1; }
latest_action_major() { # owner/repo
  local tag
  tag=$(gh api "repos/${1%%/*}/$(echo "${1#*/}" | cut -d/ -f1)/releases/latest" --jq .tag_name 2>/dev/null) || return 1
  echo "$tag" | sed -E 's/^v?([0-9]+).*/\1/'
}

cmd_check() {
  section "Go directive"
  local want m; want=$(oldest_supported_directive) || { problem "could not read supported Go releases from go.dev"; want=""; }
  echo "  supported Go: $(supported_go 2>/dev/null) (newest, oldest); directive should be go $want"
  for m in $(go_modules); do
    local have; have=$(cd "$ROOT/$m" && go mod edit -json | sed -n 's/.*"Go": "\(.*\)".*/\1/p')
    [ -n "$want" ] && [ "$have" != "$want" ] && problem "$m/go.mod has go $have, want go $want" || echo "  $m: go $have"
  done

  section "Go module dependencies"
  for m in $(go_modules); do
    echo "-- $m"
    local rows any=0 path cur lat
    rows=$(cd "$ROOT/$m" && go list -m -u -f '{{if and (not .Main) (not .Indirect) .Update}}{{.Path}} {{.Version}} {{.Update.Version}}{{end}}' all 2>&1)
    while read -r path cur lat; do
      [ -z "$path" ] && continue
      go_excluded "$path" && continue
      echo "  $path $cur -> $lat"; any=1
    done <<<"$rows"
    [ "$any" = 1 ] && problem "$m has direct dependencies with newer versions" || echo "  all current"
  done

  section "govulncheck"
  for m in $(go_modules); do
    echo "-- $m"
    (cd "$ROOT/$m" && go run golang.org/x/vuln/cmd/govulncheck@latest ./...) || problem "govulncheck reports problems in $m"
  done

  section "GitHub Actions"
  if ! command -v gh >/dev/null 2>&1; then
    note "gh is not available; skipping the GitHub Actions check"
  else
    local repo cur lat
    while read -r repo cur; do
      [ -z "$repo" ] && continue
      if action_excluded "$repo"; then note "$repo@v$cur excluded"; continue; fi
      if ! lat=$(latest_action_major "$repo") || [ -z "$lat" ]; then note "$repo: no latest release found"; continue; fi
      if [ "$lat" -gt "$cur" ]; then echo "  $repo v$cur -> v$lat"; problem "$repo is behind"; else echo "  $repo v$cur (latest v$lat)"; fi
    done < <(action_refs)
  fi

  local x
  for x in "${EXTRAS[@]}"; do "extra_check_$x"; done

  echo
  if [ "$FAILED" = 0 ]; then echo "deps-check: nothing needs attention"; else echo "deps-check: some items need attention"; fi
  return "$FAILED"
}

cmd_update() {
  local want m e
  want=$(oldest_supported_directive) || { echo "could not read supported Go releases from go.dev" >&2; return 1; }
  for m in $(go_modules); do
    section "Updating Go module: $m (go $want)"
    # Remember excluded modules' versions, so they can be put back after `go get -u`.
    local keep=()
    for e in "${GO_EXCLUDE[@]}"; do
      local p=${e%%|*} v
      v=$(cd "$ROOT/$m" && go list -m -f '{{.Version}}' "$p" 2>/dev/null) && [ -n "$v" ] && { keep+=("$p@$v"); echo "  holding $p at $v: ${e#*|}"; }
    done
    (cd "$ROOT/$m" && go mod edit -go="$want" && go get -u ./... && go get -u -t ./... &&
      { [ ${#keep[@]} = 0 ] || go get "${keep[@]}"; } && go mod tidy) || problem "updating $m failed"
  done

  local x
  for x in "${EXTRAS[@]}"; do "extra_update_$x"; done

  section "GitHub Actions"
  if ! command -v gh >/dev/null 2>&1; then
    note "gh is not available; skipping the GitHub Actions update"
  else
    local repo cur lat f
    while read -r repo cur; do
      [ -z "$repo" ] && continue
      if action_excluded "$repo"; then note "$repo excluded"; continue; fi
      if ! lat=$(latest_action_major "$repo") || [ -z "$lat" ]; then note "$repo: no latest release found"; continue; fi
      if [ "$lat" -gt "$cur" ]; then
        echo "  $repo v$cur -> v$lat"
        for f in "$ROOT"/.github/workflows/*.y*ml; do
          sed -i.bak -E "s#(uses:[[:space:]]*${repo}@)v${cur}\$#\1v${lat}#; s#(uses:[[:space:]]*${repo}@)v${cur}([[:space:]])#\1v${lat}\2#" "$f" && rm -f "$f.bak"
        done
      fi
    done < <(action_refs)
  fi
  echo
  echo "deps-update: done. Review the diff; nothing was committed, tested or pushed."
  return "$FAILED"
}

cmd_gates() { section "Gates: ${GATE_CMD[*]}"; (cd "$ROOT" && "${GATE_CMD[@]}"); }

case "${1:-}" in
  check) cmd_check ;;
  update) cmd_update ;;
  gates) cmd_gates ;;
  all)
    cmd_update || exit 1
    FAILED=0
    cmd_check || echo "deps-check still reports items; the gates run anyway" >&2
    cmd_gates ;;
  *) echo "usage: $0 check|update|gates|all" >&2; exit 2 ;;
esac
