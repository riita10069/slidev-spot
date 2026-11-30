// Messages in English and Japanese. Both tables have the same keys and the
// same {placeholders}; test/i18n.test.ts checks that. No message takes the
// token as a parameter.

export type Lang = "en" | "ja";

export const en = {
  help: [
    "Usage: slidev-spot publish <dir> [options]",
    "",
    "Publishes the Slidev deck in <dir> (its slides.md and the built SPA) to a slidev-spot server.",
    "",
    "Options:",
    "  --url <url>        the server, for example https://spot.example.com (default: $SLIDEV_SPOT_URL)",
    "  --token <token>    an API token from the Settings screen (default: $SLIDEV_SPOT_TOKEN)",
    "  --name <name>      the deck's name (default: the name of <dir>)",
    "  --prebuilt <dist>  upload this already built SPA instead of building the deck",
    "  --json             print one JSON object on stdout instead of text",
    "  -h, --help         show this help",
  ].join("\n"),
  no_command: "no command given; run: slidev-spot publish <dir> (see slidev-spot --help)",
  unknown_command: "unknown command; the only command is publish (see slidev-spot --help)",
  unknown_option: "unknown option {option} (see slidev-spot --help)",
  needs_value: "{option} needs a value (see slidev-spot --help)",
  takes_no_value: "{option} takes no value (see slidev-spot --help)",
  no_dir: "publish needs the deck's directory: slidev-spot publish <dir>",
  extra_arguments: "too many arguments; publish takes one deck directory (see slidev-spot --help)",
  no_name: "cannot name the deck after this directory; pass --name",
  missing_url: "no server URL: pass --url or set SLIDEV_SPOT_URL",
  missing_token: "no token: pass --token or set SLIDEV_SPOT_TOKEN (create one on the Settings screen of {url})",
  not_available: "cannot publish {name} to {url} yet: uploading is not available in this version of the CLI",
};

export type MessageKey = keyof typeof en;

export const ja: Record<MessageKey, string> = {
  help: [
    "使い方: slidev-spot publish <dir> [options]",
    "",
    "<dir> にある Slidev の資料 (slides.md と build した SPA) を slidev-spot に置きます。",
    "",
    "Options:",
    "  --url <url>        置き先。例: https://spot.example.com (既定: $SLIDEV_SPOT_URL)",
    "  --token <token>    設定の画面で作った API トークン (既定: $SLIDEV_SPOT_TOKEN)",
    "  --name <name>      資料の名前 (既定: <dir> の名前)",
    "  --prebuilt <dist>  資料を build せず、build 済みのこの SPA を上げる",
    "  --json             文字の代わりに JSON を一つ標準出力に書く",
    "  -h, --help         この説明を出す",
  ].join("\n"),
  no_command: "コマンドがありません。slidev-spot publish <dir> と打ってください (slidev-spot --help を参照)",
  unknown_command: "知らないコマンドです。使えるのは publish だけです (slidev-spot --help を参照)",
  unknown_option: "{option} という option はありません (slidev-spot --help を参照)",
  needs_value: "{option} には値が要ります (slidev-spot --help を参照)",
  takes_no_value: "{option} は値を取りません (slidev-spot --help を参照)",
  no_dir: "publish には資料のディレクトリが要ります: slidev-spot publish <dir>",
  extra_arguments: "引数が多すぎます。publish に渡す資料のディレクトリは一つです (slidev-spot --help を参照)",
  no_name: "このディレクトリの名前は資料の名前にできません。--name を付けてください",
  missing_url: "置き先の URL がありません。--url を付けるか SLIDEV_SPOT_URL を設定してください",
  missing_token: "トークンがありません。--token を付けるか SLIDEV_SPOT_TOKEN を設定してください ({url} の設定の画面で作れます)",
  not_available: "{name} を {url} にはまだ置けません。この版の CLI には上げる機能がありません",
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
