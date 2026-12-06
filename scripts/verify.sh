#!/usr/bin/env bash
# Fresh-clone verification of the submission rules. Run from the repo root:
#   bash scripts/verify.sh
set -u
REPO="$(cd "$(dirname "$0")/.." && pwd)"
TMP="$(mktemp -d)"
PASS=0; FAIL=0
ok()   { echo "PASS  $1"; PASS=$((PASS+1)); }
bad()  { echo "FAIL  $1"; FAIL=$((FAIL+1)); }

echo "== cloning $REPO -> $TMP (committed state only; uncommitted changes are NOT tested) =="
git clone -q "$REPO" "$TMP/repo" || { echo "FAIL  git clone"; exit 1; }
cd "$TMP/repo" || exit 1

for f in README.md SUBMISSION.md Dockerfile src tests; do
  [ -e "$f" ] && ok "required path exists: $f" || bad "missing required path: $f"
done

words=$(wc -w < SUBMISSION.md | tr -d ' ')
[ "$words" -le 800 ] && ok "SUBMISSION.md is $words words (<= 800)" || bad "SUBMISSION.md is $words words (> 800)"

grep -Eq 'FROM[^#]*:latest' Dockerfile && bad "Dockerfile uses a :latest tag" || ok "no :latest tag in Dockerfile"
if grep -Eq '^require|^\s+[a-z0-9.\-]+\.[a-z]+/' go.mod; then
  [ -f go.sum ] && ok "go.sum present for third-party modules" || bad "third-party modules but no go.sum"
else
  ok "no third-party modules (stdlib only): nothing to pin beyond the Go version"
fi
grep -q "TODO" SUBMISSION.md && echo "WARN  SUBMISSION.md still contains TODO markers"

if command -v docker >/dev/null 2>&1; then
  START=$(date +%s)
  docker build -q --target test -t yubi-verify-test . >/dev/null 2>"$TMP/test.log" && ok "docker build --target test (vet + all tests)" || { bad "docker test stage"; tail -20 "$TMP/test.log"; }
  mkdir -p out
  if make run >"$TMP/run.log" 2>&1; then ok "make run exited 0"; else bad "make run failed"; tail -30 "$TMP/run.log"; fi
  END=$(date +%s); T=$((END-START))
  [ "$T" -le 180 ] && ok "build + test + run took ${T}s (<= 180s)" || bad "took ${T}s (> 180s)"
  [ -s out/results.json ] && ok "out/results.json produced" || bad "out/results.json missing"
  [ -s out/BENCHMARKS.md ] && ok "out/BENCHMARKS.md produced" || bad "out/BENCHMARKS.md missing"
  grep -q "byte-identical" out/BENCHMARKS.md 2>/dev/null && ok "determinism check passed in benchmark" || bad "determinism line missing/failed"
else
  bad "docker not found: cannot verify one-command run (run on a machine with Docker)"
fi

echo; echo "== SUMMARY: $PASS passed, $FAIL failed =="
rm -rf "$TMP"
[ "$FAIL" -eq 0 ]
