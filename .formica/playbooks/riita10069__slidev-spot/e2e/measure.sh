#!/bin/sh
# 一つのコンテナの重さと速さを測って書き出す。上限は無く、judge は値を記録し、増えたら理由を PR に求める。
#   sh measure.sh <本体の URL> [資料の URL]
# image の大きさは、製品のリポジトリの `make image-size` が出す `<N>MB image` か `<N>MB contents` を読む。sandbox では docker を
# 使えないので contents になる。種類も一緒に書き出し、judge が image と contents を比べないようにする。
set -eu
base=${1:?usage: measure.sh <base url> [deck url]}
deck=${2:-}
size=$(make -s image-size 2>/dev/null | tail -n 1 | tr ' ' '_' || true)
case ${size} in *MB_image|*MB_contents) ;; *) size=unknown ;; esac
start=$(date +%s%N)
until curl -sf -m 1 "${base}/healthz" >/dev/null; do sleep 0.05; done
ready=$(( ($(date +%s%N) - start) / 1000000 ))
open=unknown
if [ -n "${deck}" ]; then
  t=$(curl -s -o /dev/null -w '%{time_total}' "${deck}")
  open=$(awk "BEGIN { printf \"%d\", ${t} * 1000 }")
fi
printf 'MEASURE image=%s healthz_ms=%s deck_open_ms=%s\n' "${size}" "${ready}" "${open}"
