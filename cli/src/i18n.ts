// Messages in English and Japanese. Both tables have the same keys and the
// same {placeholders}; test/i18n.test.ts checks that. No message takes the
// token as a parameter.

export type Lang = "en" | "ja";

export const en = {
  help: [
    "Usage: slidev-spot publish <dir> [options]",
    "       slidev-spot search [<words>...] [--tag <tag>] [options]",
    "",
    "publish puts the Slidev deck in <dir> (its slides.md and the built SPA) on a slidev-spot server.",
    "Without --prebuilt it first runs slidev build in <dir> and uploads <dir>/dist: the deck's own slidev,",
    "or, for a bare slides.md with no package.json, @slidev/cli and the deck's theme fetched with npx.",
    "",
    "search lists the decks you can see that contain every word (in the title, the slides.md text or the",
    "tags) and, with --tag, have that tag; with neither, all of them, the latest updated first.",
    "",
    "Options:",
    "  --url <url>        the server, for example https://spot.example.com (default: $SLIDEV_SPOT_URL)",
    "  --token <token>    an API token from the Settings screen, or an OAuth access token of the server",
    "                     issued without resource or for <url>/api (default: $SLIDEV_SPOT_TOKEN)",
    "  --name <name>      the deck's name (default: the name of <dir>)",
    "  --prebuilt <dist>  upload this already built SPA instead of running slidev build",
    "  --tag <tag>        search: only the decks with this tag",
    "  --json             print one JSON object on stdout instead of text",
    "  -h, --help         show this help",
  ].join("\n"),
  no_command: "no command given; run: slidev-spot publish <dir> or slidev-spot search <words> (see slidev-spot --help)",
  unknown_command: "unknown command; the commands are publish and search (see slidev-spot --help)",
  not_for_command: "{command} takes no {option} (see slidev-spot --help)",
  unknown_option: "unknown option {option} (see slidev-spot --help)",
  needs_value: "{option} needs a value (see slidev-spot --help)",
  takes_no_value: "{option} takes no value (see slidev-spot --help)",
  no_dir: "publish needs the deck's directory: slidev-spot publish <dir>",
  extra_arguments: "too many arguments; publish takes one deck directory (see slidev-spot --help)",
  no_name: "cannot name the deck after this directory; pass --name",
  missing_url: "no server URL: pass --url or set SLIDEV_SPOT_URL",
  missing_token: "no token: pass --token or set SLIDEV_SPOT_TOKEN (an API token from the Settings screen of {url}, or an OAuth access token issued without resource or for {url}/api)",
  invalid_url: "the server URL is not an http:// or https:// URL: check --url or SLIDEV_SPOT_URL",
  slidev_not_installed: "{dir} has a package.json but no node_modules/.bin/slidev: run npm install in {dir}, or pass --prebuilt <dist>",
  building_with_npx: "{dir} has no slidev of its own; building it with npx and {packages} from the npm registry",
  npx_not_run: "cannot run npx ({reason}) to build {dir}: install Node.js with npm, run npm install in {dir}, or pass --prebuilt <dist>",
  build_not_run: "cannot run {path} ({reason}): check that it can be executed, or run npm install in the deck's directory again",
  npx_failed: "npx could not fetch {packages} from the npm registry (exit status {status}); its output is above: check the network, npm's proxy settings and the theme and addons in the headmatter, or pass --prebuilt <dist>",
  build_failed: "slidev build failed in {dir} (exit status {status}); its output is above",
  build_missing_index: "slidev build finished but {dist} has no index.html: publish uploads dist; pass --prebuilt <dist> if the deck builds elsewhere",
  local_missing_slides: "{dir} has no slides.md: pass the directory of the Slidev deck",
  local_missing_index: "{dist} has no index.html: pass the directory slidev build wrote, usually dist",
  local_symlink: "cannot upload {path} in {dist}: it is a symbolic link; the dist takes regular files and directories only",
  local_special: "cannot upload {path} in {dist}: it is not a regular file or a directory",
  local_changed: "{path} in {dist} changed while it was being packed; wait for the build to finish and try again",
  unreadable: "cannot read {path} ({reason}): check that the file exists and can be read",
  unwritable: "cannot write the archive of the dist in the temporary directory {path} ({reason}): check its free space and permissions, or set TMPDIR",
  unreachable: "cannot reach {url} ({reason}): check SLIDEV_SPOT_URL or --url",
  unexpected_response: "{url} answered HTTP {status}, which is not what a slidev-spot server answers: is SLIDEV_SPOT_URL a slidev-spot server?",
  refused_token: "{url} refused the token; it may have expired or been revoked: create one at {url}/settings, or get an OAuth access token without resource or for {url}/api, and set SLIDEV_SPOT_TOKEN",
  refused_name: "{url} refused the deck name {name}: use 1 to 64 characters without control characters, or pass --name",
  refused_forbidden: "{url} does not let this account publish decks: ask an admin of {url}",
  refused_slides: "{url} got no usable slides.md: check {dir}/slides.md and try again",
  refused_index: "{url} found no index.html at the root of the dist: pass the directory slidev build wrote, usually dist",
  refused_archive: "{url} refused the dist archive: the dist takes regular files and directories with plain relative paths",
  refused_too_large: "the deck is too large for {url}: keep dist under 200 MB and 50,000 files, and slides.md under 10 MiB",
  refused_request: "{url} could not read the upload: this CLI may not match the server; get the CLI again from {url}",
  refused_internal: "{url} failed while publishing: try again later, or ask an admin of {url} to check the server log",
  refused_other: "{url} refused the upload with HTTP {status} ({code}): try again, or ask an admin of {url}",
  published_new: "published \"{title}\" as the new deck {name} (version {version})",
  published_replaced: "published \"{title}\" as version {version} of your deck {name}",
  no_decks: "no decks yet",
  no_match: "no decks match",
  search_refused_request: "{url} could not run this search: use fewer or shorter words (at most 1024 bytes in all), or get the CLI again from {url}",
  search_refused_internal: "{url} failed while searching: try again later, or ask an admin of {url} to check the server log",
  search_refused_other: "{url} refused the search with HTTP {status} ({code}): try again, or ask an admin of {url}",
};

export type MessageKey = keyof typeof en;

export const ja: Record<MessageKey, string> = {
  help: [
    "使い方: slidev-spot publish <dir> [options]",
    "        slidev-spot search [<words>...] [--tag <tag>] [options]",
    "",
    "publish は、<dir> にある Slidev の資料 (slides.md と build した SPA) を slidev-spot に置きます。",
    "--prebuilt が無いときは、先に <dir> で slidev build を実行し、<dir>/dist を上げます。資料に入っている slidev を使い、",
    "package.json の無い slides.md だけの資料なら、@slidev/cli と資料の theme を npx で取って使います。",
    "",
    "search は、見られる資料のうち、どの語も (題、slides.md の本文、タグのどこかに) 含み、--tag があればそのタグの付いたものを並べます。",
    "どちらも無ければ、見られる資料をすべて、更新の新しい順に並べます。",
    "",
    "Options:",
    "  --url <url>        置き先。例: https://spot.example.com (既定: $SLIDEV_SPOT_URL)",
    "  --token <token>    設定の画面で作った API トークンか、resource を付けずに (または <url>/api に) 取った",
    "                     OAuth の access token (既定: $SLIDEV_SPOT_TOKEN)",
    "  --name <name>      資料の名前 (既定: <dir> の名前)",
    "  --prebuilt <dist>  slidev build を実行せず、build 済みのこの SPA を上げる",
    "  --tag <tag>        search: このタグの付いた資料だけ",
    "  --json             文字の代わりに JSON を一つ標準出力に書く",
    "  -h, --help         この説明を出す",
  ].join("\n"),
  no_command: "コマンドがありません。slidev-spot publish <dir> か slidev-spot search <words> と打ってください (slidev-spot --help を参照)",
  unknown_command: "知らないコマンドです。使えるのは publish と search です (slidev-spot --help を参照)",
  not_for_command: "{command} は {option} を取りません (slidev-spot --help を参照)",
  unknown_option: "{option} という option はありません (slidev-spot --help を参照)",
  needs_value: "{option} には値が要ります (slidev-spot --help を参照)",
  takes_no_value: "{option} は値を取りません (slidev-spot --help を参照)",
  no_dir: "publish には資料のディレクトリが要ります: slidev-spot publish <dir>",
  extra_arguments: "引数が多すぎます。publish に渡す資料のディレクトリは一つです (slidev-spot --help を参照)",
  no_name: "このディレクトリの名前は資料の名前にできません。--name を付けてください",
  missing_url: "置き先の URL がありません。--url を付けるか SLIDEV_SPOT_URL を設定してください",
  missing_token: "トークンがありません。--token を付けるか SLIDEV_SPOT_TOKEN を設定してください ({url} の設定の画面で作る API トークンか、resource を付けずに (または {url}/api に) 取った OAuth の access token)",
  invalid_url: "置き先の URL が http:// か https:// の URL ではありません。--url か SLIDEV_SPOT_URL を確かめてください",
  slidev_not_installed: "{dir} に package.json はありますが node_modules/.bin/slidev がありません。{dir} で npm install を実行するか、--prebuilt <dist> を付けてください",
  building_with_npx: "{dir} には slidev が入っていないので、npm の registry の {packages} を npx で使って build します",
  npx_not_run: "{dir} を build する npx を実行できません ({reason})。npm の付いた Node.js を入れるか、{dir} で npm install を実行するか、--prebuilt <dist> を付けてください",
  build_not_run: "{path} を実行できません ({reason})。実行できるファイルかを確かめるか、資料の directory でもう一度 npm install を実行してください",
  npx_failed: "npx が npm の registry から {packages} を取れませんでした (終了コード {status})。上に出ているのがその出力です。network と npm の proxy の設定、資料の headmatter の theme と addons の名前を確かめるか、--prebuilt <dist> を付けてください",
  build_failed: "{dir} の slidev build が失敗しました (終了コード {status})。上に出ているのがその出力です",
  build_missing_index: "slidev build は終わりましたが、{dist} に index.html がありません。publish が上げるのは dist です。別の場所に build する資料なら --prebuilt <dist> を付けてください",
  local_missing_slides: "{dir} に slides.md がありません。Slidev の資料の directory を渡してください",
  local_missing_index: "{dist} に index.html がありません。slidev build が書き出した directory (ふつうは dist) を渡してください",
  local_symlink: "{dist} の中の {path} は上げられません。symbolic link です。dist に入れられるのは普通のファイルと directory だけです",
  local_special: "{dist} の中の {path} は上げられません。普通のファイルでも directory でもありません",
  local_changed: "{dist} の中の {path} が、まとめている間に変わりました。build が終わるのを待ってから、もう一度試してください",
  unreadable: "{path} を読めません ({reason})。ファイルがあり、読めることを確かめてください",
  unwritable: "dist をまとめたものを一時 directory の {path} に書けません ({reason})。空きと権限を確かめるか、TMPDIR を設定してください",
  unreachable: "{url} につながりません ({reason})。SLIDEV_SPOT_URL か --url を確かめてください",
  unexpected_response: "{url} の答え (HTTP {status}) は slidev-spot の答えではありません。SLIDEV_SPOT_URL は slidev-spot の URL ですか",
  refused_token: "{url} がトークンを受け付けませんでした。期限が切れたか、取り消されたのかもしれません。{url}/settings で作り直すか、resource を付けずに (または {url}/api に) OAuth の access token を取り直して、SLIDEV_SPOT_TOKEN に設定してください",
  refused_name: "{url} が資料の名前 {name} を受け付けませんでした。制御文字を含まない 1 から 64 文字にするか、--name を付けてください",
  refused_forbidden: "{url} はこのアカウントに資料を置かせません。{url} の管理者に頼んでください",
  refused_slides: "{url} に使える slides.md が届きませんでした。{dir}/slides.md を確かめて、もう一度試してください",
  refused_index: "{url} は dist の一番上に index.html を見つけられませんでした。slidev build が書き出した directory (ふつうは dist) を渡してください",
  refused_archive: "{url} が dist を受け付けませんでした。dist に入れられるのは、素直な相対 path の普通のファイルと directory だけです",
  refused_too_large: "資料が {url} には大きすぎます。dist は 200 MB と 50,000 ファイルまで、slides.md は 10 MiB までにしてください",
  refused_request: "{url} が上げたものを読めませんでした。CLI とサーバーの版が合っていないのかもしれません。{url} から CLI を取り直してください",
  refused_internal: "{url} が資料を置く途中で失敗しました。時間をおいて試すか、{url} の管理者にサーバーのログを見てもらってください",
  refused_other: "{url} が HTTP {status} ({code}) で断りました。もう一度試すか、{url} の管理者に相談してください",
  published_new: "「{title}」を新しい資料 {name} (版 {version}) として置きました",
  published_replaced: "「{title}」を、あなたの資料 {name} の版 {version} として置きました",
  no_decks: "まだ資料がありません",
  no_match: "一致する資料はありません",
  search_refused_request: "{url} はこの検索を実行できませんでした。語を減らすか短くするか (全部で 1024 バイトまで)、{url} から CLI を取り直してください",
  search_refused_internal: "{url} が検索の途中で失敗しました。時間をおいて試すか、{url} の管理者にサーバーのログを見てもらってください",
  search_refused_other: "{url} が HTTP {status} ({code}) で検索を断りました。もう一度試すか、{url} の管理者に相談してください",
};

const tables: Record<Lang, Record<MessageKey, string>> = { en, ja };

// The first non-empty of LC_ALL, LC_MESSAGES and LANG decides, as in POSIX;
// with none of them set, the locale Node's Intl resolved. Japanese for "ja"
// and "ja_JP.UTF-8", English for everything else.
export function pickLang(env: NodeJS.ProcessEnv): Lang {
  const locale =
    [env.LC_ALL, env.LC_MESSAGES, env.LANG].find((v) => v !== undefined && v !== "") ??
    Intl.DateTimeFormat().resolvedOptions().locale;
  return locale.toLowerCase().startsWith("ja") ? "ja" : "en";
}

export type Translate = (key: MessageKey, params?: Record<string, string>) => string;

export function translator(lang: Lang): Translate {
  const table = tables[lang];
  return (key, params = {}) =>
    table[key].replace(/\{(\w+)\}/g, (whole, name: string) => params[name] ?? whole);
}
