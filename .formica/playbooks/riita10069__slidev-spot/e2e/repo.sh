#!/bin/sh
# 作業ツリーのファイルを読むだけのコマンドを一つ走らせる。リリースの文書、README の版、消したはずのファイルのように、走っている
# 製品の画面には出ず、リポジトリにだけある振る舞いを確かめる (#85、#87)。書き換えるコマンドは走らせない。
#   sh repo.sh grep|test|ls|cat|wc|git <引数...>
# git は diff、show、log、ls-files、grep だけ。コマンドの出力と exit をそのまま返す。grep は見つからなければ exit 1 なので、
# 無いことを確かめる step は expect に failed を書く。
cmd=$1
[ -n "$cmd" ] || { echo "usage: repo.sh grep|test|ls|cat|wc|git <args...>" >&2; exit 2; }
shift
case $cmd in
  grep|test|ls|cat|wc) exec "$cmd" "$@" ;;
  git)
    case $1 in
      diff|show|log|ls-files|grep) exec git --no-pager "$@" ;;
      *) echo "repo probe: git $1 is not a read-only command it runs" >&2; exit 2 ;;
    esac ;;
  *) echo "repo probe: $cmd is not a read-only command it runs" >&2; exit 2 ;;
esac
