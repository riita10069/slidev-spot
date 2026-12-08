#!/bin/bash
# usage: run.sh <backend: sqlite|postgres> [all|old|new|delete]   logs everything to $OUT/<backend>/ (default /tmp/upgrade-logs)
set -u
cd "$(dirname "$0")/../../.."
B=$1; L=${OUT:-/tmp/upgrade-logs}/$B; mkdir -p $L
unset OIDC_ISSUER OIDC_CLIENT_ID OIDC_CLIENT_SECRET TEST_DATABASE_URL
export PORT=3000 DECKS_PORT=3001 PUBLIC_URL=http://127.0.0.1:3000 DECKS_URL=http://127.0.0.1:3001 BASE=http://127.0.0.1:3000
export ADMIN_USERNAME=admin ADMIN_PASSWORD=formica-playbook-admin DECKS=/tmp/slidev-spot-decks
export DATA_DIR=/tmp/upgrade-$B
if [ $B = postgres ]; then export DATABASE_URL=postgres://spot@127.0.0.1:5432/spot_upgrade?sslmode=disable; else unset DATABASE_URL; fi
OLD=/tmp/spot-0.2.0/bin/slidev-spot; NEW=$PWD/bin/slidev-spot
TGZ=http://127.0.0.1:3000/cli/slidev-spot.tgz
x() { echo "\$ $*"; "$@"; echo "exit $?"; }
stop() { echo "\$ pkill -x slidev-spot"; pkill -x slidev-spot; for i in $(seq 100); do curl -s -m 1 -o /dev/null $BASE/healthz || break; sleep 0.1; done; sleep 0.3; echo "stopped: healthz $(curl -s -m 1 -o /dev/null -w '%{http_code}' $BASE/healthz)"; }
start() { echo "\$ $1 > $2 2>&1 &"; (setsid $1 > $2 2>&1 &); for i in $(seq 100); do curl -sf -m 1 -o /dev/null $BASE/healthz && break; sleep 0.1; done; echo "healthz $(curl -s -m 1 -o /dev/null -w '%{http_code}' $BASE/healthz)"; echo "--- $2:"; cat $2; }
phase=${2:-all}
if [ $phase = all -o $phase = old ]; then
{
date -u +"start %FT%TZ"
stop
echo "DATA_DIR=$DATA_DIR DATABASE_URL=${DATABASE_URL:-unset}"
rm -rf $DATA_DIR $DECKS; mkdir -p $DATA_DIR
if [ $B = postgres ]; then x dropdb -h 127.0.0.1 -U spot --if-exists spot_upgrade; x createdb -h 127.0.0.1 -U spot spot_upgrade; fi
x sh .formica/playbooks/riita10069__slidev-spot/data/unpack-decks.sh $DECKS
KEY=$(npm cache npx ls | grep "$TGZ" | cut -d: -f1); if [ -n "$KEY" ]; then x npm cache npx rm $KEY; fi
echo "npx cache before 0.2.0: $(npm cache npx ls 2>&1 | tr '\n' ' ')"
start $OLD $L/old.log
x node docs/investigations/upgrade-0.2.0-to-0.3.0/walk.mjs seed $L/state.json
echo "\$ $OLD token create --user admin --local --name upgrade"; TOKEN=$($OLD token create --user admin --local --name upgrade); echo "exit $? -> ${TOKEN:0:4}…"; echo "$TOKEN" > $L/token
x curl -s -o /dev/null -w 'GET /api/me with the token -> %{http_code}\n' -H "authorization: Bearer $TOKEN" $BASE/api/me
echo "\$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes $TGZ search sales --json   (0.2.0's served CLI)"
SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=$TOKEN timeout 300 npx --yes $TGZ search sales --json 2>&1 | cut -c1-300; echo "exit ${PIPESTATUS[0]}"
echo "npx cache: $(npm cache npx ls 2>&1 | tr '\n' ' ')"
for d in $(ls -d $(npm config get cache)/_npx/*/node_modules/slidev-spot 2>/dev/null); do echo "$d: $(grep '"version"' $d/package.json)"; done
x ls $DATA_DIR $DATA_DIR/decks
stop
date -u +"end %FT%TZ"
} 2>&1 | tee $L/old.out
fi
if [ $phase = all -o $phase = new ]; then
{
date -u +"start %FT%TZ"
TOKEN=$(cat $L/token)
S=$L/state.json; SALES=$(python3 -c "import json;print(json.load(open('$S'))['sales'])"); DESIGN=$(python3 -c "import json;print(json.load(open('$S'))['design'])")
start $NEW $L/new.log
echo "migration errors in log: $(grep -ci 'migrat\|level=ERROR' $L/new.log)"
x node docs/investigations/upgrade-0.2.0-to-0.3.0/walk.mjs check $S
x curl -s -w ' <- GET /api/me with the 0.2.0 token -> %{http_code}\n' -H "authorization: Bearer $TOKEN" $BASE/api/me
echo "\$ ls $DATA_DIR/decks"; ls $DATA_DIR/decks
echo "\$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes $TGZ delete $SALES --yes --json"
SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=$TOKEN timeout 300 npx --yes $TGZ delete $SALES --yes --json 2>&1 | tail -5; rc=${PIPESTATUS[0]}; echo "exit $rc"
for d in $(ls -d $(npm config get cache)/_npx/*/node_modules/slidev-spot 2>/dev/null); do echo "$d: $(grep '"version"' $d/package.json)"; done
echo "first delete attempt exit: $rc"
stop
date -u +"end %FT%TZ"
} 2>&1 | tee $L/new.out
fi
if [ $phase = all -o $phase = delete ]; then
{
date -u +"start %FT%TZ"
TOKEN=$(cat $L/token)
S=$L/state.json; SALES=$(python3 -c "import json;print(json.load(open('$S'))['sales'])")
start $NEW $L/new2.log
echo "\$ npm cache npx ls"; npm cache npx ls; echo "exit $?"
echo "\$ npm cache npx rm"; npm cache npx rm 2>&1 | grep -v '^npm error *$' | head -3; echo "exit ${PIPESTATUS[0]}"
KEY=$(npm cache npx ls | grep "$TGZ" | cut -d: -f1)
if [ -n "$KEY" ]; then echo "\$ npm cache npx rm $KEY"; npm cache npx rm $KEY 2>&1; echo "exit $?"; echo "\$ npm cache npx ls"; npm cache npx ls; fi
echo "\$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes $TGZ delete $SALES --yes --json"
SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=$TOKEN timeout 300 npx --yes $TGZ delete $SALES --yes --json 2>&1 | tail -5; echo "exit ${PIPESTATUS[0]}"
for d in $(ls -d $(npm config get cache)/_npx/*/node_modules/slidev-spot 2>/dev/null); do echo "$d: $(grep '"version"' $d/package.json)"; done
x node docs/investigations/upgrade-0.2.0-to-0.3.0/walk.mjs after-delete $S $SALES
echo "\$ ls $DATA_DIR/decks"; ls $DATA_DIR/decks; echo "decks/$SALES exists: $(test -e $DATA_DIR/decks/$SALES && echo yes || echo no)"
echo "--- $L/new2.log (tail):"; tail -15 $L/new2.log | cut -c1-260
stop
date -u +"end %FT%TZ"
} 2>&1 | tee $L/delete.out
fi
