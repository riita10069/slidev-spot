#!/bin/sh
# playbook の資料を展開する。固定層の file は文字として sandbox に届くので、資料は build した SPA ごと tar を base64 にして持つ。
#   sh unpack-decks.sh <展開する先>
# 展開した先には、資料ごとに slides.md と、そのソースと、slidev build した dist ができる。dist は --base ./ と hash の router で
# build してあり、どの path に置いても開ける。
set -eu
out=${1:?usage: unpack-decks.sh <dir>}
mkdir -p "${out}"
for f in "$(dirname "$0")"/decks/*.tgz.b64; do
  base64 -d "${f}" | tar -xzf - -C "${out}"
done
ls "${out}"
