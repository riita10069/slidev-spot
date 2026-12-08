#!/bin/sh
# コマンドを擬似端末の上で走らせ、決めた答えを打ち込む。CLI の delete は、端末のときだけ消す資料の名を出して確かめを求める
# (#79 の FR-006)。probe の標準入力は端末でないので、ふつうの cli の probe では確かめの問いが見えない。
#   sh tty.sh <答え> <コマンド> [引数...]
# 答えに改行を付けて標準入力に流し、python3 の pty で子を端末につなぐ。子の出力は問いを含めてそのまま出し、子の exit を返す。
answer=$1
shift
[ $# -gt 0 ] || { echo "usage: tty.sh <answer> <command> [args...]" >&2; exit 2; }
printf '%s\n' "$answer" | python3 -c 'import os, pty, sys; s = pty.spawn(sys.argv[1:]); sys.exit(os.waitstatus_to_exitcode(s) if hasattr(os, "waitstatus_to_exitcode") else s >> 8)' "$@"
