#!/bin/sh
# Boots a built slidev-spot image as the README's Quick start does and runs the
# smoke check (test/e2e/tools/smoke.ts) against it from the outside:
#
#   sh test/e2e/tools/release-image-check.sh <image>
#
# The container publishes its ports on loopback only (CHECK_APP_PORT, default
# 3000, and CHECK_DECKS_PORT, default 3001), with PUBLIC_URL and DECKS_URL on
# localhost and an admin whose password is made here and passed to docker and
# the smoke check by name in the environment, never on a command line or in
# the output (on GitHub Actions it is masked first). It waits for /healthz up
# to CHECK_HEALTH_TIMEOUT seconds (default 90). The container and its volume
# are removed at the end, whatever happened; after a failure the container's
# log is printed first (the server never logs passwords or tokens). Each
# failure of the check itself is one `release-image-check: ...` line on
# stderr. CHECK_SMOKE replaces the smoke command, for the unit test only.
set -eu

say() { printf 'release-image-check: %s\n' "$*" >&2; }
fail() { say "$*"; exit 1; }

if [ $# -ne 1 ] || [ -z "$1" ]; then
	say "usage: sh test/e2e/tools/release-image-check.sh <image>"
	exit 2
fi
image=$1
repo=$(cd "$(dirname "$0")/../../.." && pwd)
app_port=${CHECK_APP_PORT:-3000}
decks_port=${CHECK_DECKS_PORT:-3001}
health_timeout=${CHECK_HEALTH_TIMEOUT:-90}
for n in "$app_port" "$decks_port" "$health_timeout"; do
	case $n in
	'' | *[!0-9]*) say "CHECK_APP_PORT, CHECK_DECKS_PORT and CHECK_HEALTH_TIMEOUT must be whole numbers"; exit 2 ;;
	esac
done

docker info >/dev/null 2>&1 || fail "docker is not reachable (docker info failed), so $image cannot be checked here"
docker image inspect "$image" >/dev/null 2>&1 || fail "docker image inspect $image failed: build or pull the image first"

password=$(node -e 'process.stdout.write(require("node:crypto").randomBytes(24).toString("base64url"))') ||
	fail "node could not make the admin password"
if [ "${GITHUB_ACTIONS:-}" = true ]; then
	printf '::add-mask::%s\n' "$password"
fi
suffix=$(node -e 'process.stdout.write(require("node:crypto").randomBytes(4).toString("hex"))') ||
	fail "node could not make the container's name"
name=slidev-spot-check-$$-$suffix
volume=$name

# True only when the inspect command "$@" fails saying there is no such
# container, volume or object (not when, say, the daemon cannot be reached,
# which may say "no such host").
gone() {
	out=$("$@" 2>&1 >/dev/null) && return 1
	case $out in
	*[Nn]o\ such\ container* | *[Nn]o\ such\ volume* | *[Nn]o\ such\ object*) return 0 ;;
	*) return 1 ;;
	esac
}

started=
cleanup() {
	status=$?
	trap - EXIT
	if [ "$status" -ne 0 ] && [ -n "$started" ]; then
		if docker inspect "$name" >/dev/null 2>&1; then
			echo "== docker logs $name" >&2
			docker logs "$name" >&2 2>&1 || echo "== docker logs $name failed" >&2
		fi
	fi
	# A failed docker run may have made neither: a removal that failed only
	# counts when docker does not say there is no such container or volume.
	docker rm -f "$name" >/dev/null 2>&1 || gone docker inspect "$name" ||
		say "docker rm -f $name failed"
	docker volume rm -f "$volume" >/dev/null 2>&1 || gone docker volume inspect "$volume" ||
		say "docker volume rm -f $volume failed"
	exit "$status"
}
# cleanup runs on every exit; an interrupt or a TERM exits with its signal's
# status (130, 143), which cleanup then keeps.
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

app=http://localhost:$app_port
decks=http://localhost:$decks_port
started=1
# The values are given to docker run in its environment only; -e names them.
PUBLIC_URL=$app DECKS_URL=$decks ADMIN_USERNAME=admin ADMIN_PASSWORD=$password \
	docker run -d --name "$name" \
	-p "127.0.0.1:$app_port:3000" -p "127.0.0.1:$decks_port:3001" \
	-v "$volume:/data" \
	-e PUBLIC_URL -e DECKS_URL -e ADMIN_USERNAME -e ADMIN_PASSWORD \
	"$image" >/dev/null || fail "docker run $image failed"

deadline=$(($(date +%s) + health_timeout))
while ! curl -sf -m 2 -o /dev/null "$app/healthz"; do
	running=$(docker inspect -f '{{.State.Running}}' "$name" 2>/dev/null) || running=
	[ "$running" = true ] || fail "the container exited before $app/healthz answered"
	[ "$(date +%s)" -lt "$deadline" ] || fail "$app/healthz did not answer within $health_timeout s"
	sleep 1
done

status=0
if [ -n "${CHECK_SMOKE:-}" ]; then
	ADMIN_USERNAME=admin ADMIN_PASSWORD=$password "$CHECK_SMOKE" "$app" "$decks" || status=$?
else
	ADMIN_USERNAME=admin ADMIN_PASSWORD=$password node "$repo/test/e2e/tools/smoke.ts" "$app" "$decks" || status=$?
fi
[ "$status" -eq 0 ] || { say "the smoke check of $image failed (exit $status)"; exit "$status"; }
echo "release-image-check: $image booted and passed the smoke check"
