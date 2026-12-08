#!/bin/bash
# Runs the `changes` step's script, taken from ci.yml as it is, under GitHub's
# bash -eo pipefail, against a fake git that prints the given file list.
set -u
script=$(node -e '
const s=require("fs").readFileSync(".github/workflows/ci.yml","utf8");
const i=s.indexOf("        id: changes");
const r=s.indexOf("        run: |\n",i)+"        run: |\n".length;
const end=s.indexOf("\n      - uses:",r);
process.stdout.write(s.slice(r,end).split("\n").map(l=>l.slice(10)).join("\n")+"\n")')
d=$(mktemp -d); mkdir "$d/bin"
printf '#!/bin/sh\nprintf "%%s\\n" "git $*" >> "%s/git.args"; [ -f "%s/fail" ] && { echo "fatal: bad object abc123" >&2; exit 128; }; cat "%s/files"\n' "$d" "$d" "$d" > "$d/bin/git"; chmod +x "$d/bin/git"
t() {
  : > "$d/out"; : > "$d/sum"
  printf '%b' "$2" > "$d/files"
  PATH="$d/bin:$PATH" EVENT=$1 BASE_SHA=abc123 GITHUB_OUTPUT="$d/out" GITHUB_STEP_SUMMARY="$d/sum" \
    bash --noprofile --norc -eo pipefail -c "$script"
  rc=$?
  echo "event=$1 files=$(head -c 60 "$d/files" | tr '\n' ' ')($(wc -l < "$d/files") lines) -> exit $rc output=[$(cat "$d/out")] summary=[$(cat "$d/sum")]"
}
t push ''
t pull_request 'README.md\ndocs/x.md\n'
t pull_request 'docs/x.md\nDockerfile\n'
t pull_request '.dockerignore\n'
t pull_request 'go.sum\n'
t pull_request 'internal/x/y.go\n'
t pull_request 'ui/src/a.vue\n'
t pull_request 'test/e2e/tools/smoke.ts\n'
t pull_request 'test/e2e/tools/smoke.test.ts\n'
t pull_request 'test/e2e/fixtures/onboarding/slides.md\n'
t pull_request '.github/workflows/release.yml\n'
t pull_request '.github/workflows/other.yml\n'
t pull_request 'docs/Dockerfile.md\n'
big=$(for i in $(seq 200000); do printf 'docs/file-%s.md\\n' "$i"; done)
t pull_request "Makefile\n$big"
touch "$d/fail"; t pull_request 'Dockerfile\n'; rm "$d/fail"
echo "git calls:"; sort "$d/git.args" | uniq -c
