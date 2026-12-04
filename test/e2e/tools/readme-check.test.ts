import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { test, type TestContext } from 'node:test'
import { fileURLToPath } from 'node:url'

import {
  anchors,
  docs,
  fences,
  headings,
  images,
  jaImage,
  links,
  mermaidStructure,
  parityProblems,
  problems,
  repoRoot,
  repoUrl,
  slug,
  translations,
  uiSources,
} from './readme-check.ts'

const script = fileURLToPath(new URL('./readme-check.ts', import.meta.url))

// A repository of the given files (path -> content), removed after the test.
function fixture(t: TestContext, files: Record<string, string | Buffer>): string {
  const root = mkdtempSync(join(tmpdir(), 'readme-check-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  for (const [path, content] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true })
    writeFileSync(join(root, path), content)
  }
  return root
}

const still = Buffer.alloc(1000)

// A small repository whose README and guide have no problem.
const clean = {
  'README.md': [
    '# App',
    '',
    '![The deck list](docs/assets/list.webp "The list")',
    '',
    '<picture>',
    '  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/list-dark.webp 1x, ./docs/assets/list.webp?v=2 2x">',
    '  <img',
    '    alt="The deck list"',
    "    src='docs/assets/list.webp'>",
    '</picture>',
    '',
    '[![Demo](docs/assets/demo-en.webp)](docs/guide.md#set-up)',
    '',
    '## Publishing with the CLI',
    '',
    'See [the guide](docs/guide.md), [its setup](./docs/guide.md#set-up), [the tools](docs/), [below](#publishing-with-the-cli),',
    `[the source](${repoUrl}/blob/main/docs/guide.md#set-up), [the tree](${repoUrl}/tree/main/docs),`,
    `[the issues](${repoUrl}/issues), [the home](${repoUrl}#publishing-with-the-cli) and <a href="docs/guide.md#top-of-the-guide">the top</a>.`,
    '[Mail](mailto:a@example.com), [Node](https://nodejs.org/#x), <https://example.com/>.',
    '',
    '[guide]: docs/guide.md#設定',
    '',
    '```markdown',
    '![not an image](https://example.com/x.png) [not a link](missing.md)',
    '```',
    '',
    'Code: `![x](http://example.com/x.png)` and `[x](missing.md#nowhere)`.',
    '<!-- ![a comment](gone.webp) -->',
    '',
  ].join('\n'),
  'docs/guide.md': ['<a id="top-of-the-guide"></a>', '# Guide', '', '## Set up', '', '## 設定', '', '[Back](../README.md#app)', ''].join('\n'),
  'docs/assets/list.webp': still,
  'docs/assets/list-dark.webp': still,
  'docs/assets/demo-en.webp': Buffer.alloc(600_000),
  'ui/src/pages/HomePage.vue': `<script setup lang="ts">\nconst publishDocs = '${repoUrl}#publishing-with-the-cli'\n</script>\n`,
  'ui/src/pages/HomePage.test.ts': `const url = '${repoUrl}#not-checked-in-a-test'\n`,
  'ui/src/pages/HomePage.stories.ts': `const url = '${repoUrl}#not-checked-in-a-story'\n`,
}

const docList = ['README.md', 'docs/guide.md']

test('slug makes the anchors GitHub makes', () => {
  assert.equal(slug('Single sign-on (OIDC)'), 'single-sign-on-oidc')
  assert.equal(slug('Why decks are on a separate origin'), 'why-decks-are-on-a-separate-origin')
  assert.equal(slug('Visibility & share links'), 'visibility--share-links')
  assert.equal(slug('すぐに動かす'), 'すぐに動かす')
  assert.equal(slug('設定'), '設定')
  assert.equal(slug('CI が確かめること'), 'ci-が確かめること')
  assert.equal(slug('The `DATA_DIR` **volume**'), 'the-data_dir-volume')
  assert.equal(slug('See [the CLI](cli/README.md) <sup>new</sup>'), 'see-the-cli-new')
  assert.equal(slug("What's in it?"), 'whats-in-it')
})

test('anchors numbers repeated headings and takes HTML ids, not code', () => {
  const markdown = [
    '# Guide',
    '## English',
    '### Configuration',
    '## 日本語',
    '### Configuration',
    '### Configuration ##',
    '#not-a-heading',
    '```',
    '## Inside a fence',
    '```',
    '~~~',
    '## Inside a tilde fence',
    '~~~',
    '<a name="old-name"></a> <div id="box"></div> `<a id="in-code"></a>`',
  ].join('\n')
  assert.deepEqual([...anchors(markdown)].sort(), ['box', 'configuration', 'configuration-1', 'configuration-2', 'english', 'guide', 'old-name', '日本語'])
})

test('images finds markdown images, <img> and <source> candidates, not code', () => {
  const markdown = [
    '![A list](docs/a.webp) and ![](b.webp "title")',
    '<picture>',
    '  <source srcset="a-dark.webp" media="(prefers-color-scheme: dark)">',
    '  <source srcset="c.webp 1x, d.webp 2x">',
    '  <img',
    "    alt='The list'",
    '    src="docs/a.webp">',
    '</picture>',
    '```',
    '![fenced](http://example.com/x.png) <img src="fenced.png">',
    '```',
    '`![inline](http://example.com/x.png)` `<img src="inline.png">`',
    '<img src=bare.webp>',
  ].join('\n')
  assert.deepEqual(images(markdown), [
    { src: 'docs/a.webp', alt: 'A list', line: 1 },
    { src: 'b.webp', alt: '', line: 1 },
    { src: 'a-dark.webp', alt: undefined, line: 3 },
    { src: 'c.webp', alt: undefined, line: 4 },
    { src: 'd.webp', alt: undefined, line: 4 },
    { src: 'docs/a.webp', alt: 'The list', line: 5 },
    { src: 'bare.webp', alt: '', line: 13 },
  ])
})

test('links finds markdown links, definitions and <a href>, not images or code', () => {
  const markdown = [
    '[One](a.md) ![image](i.webp) [![badge](b.svg)](https://example.com/b)',
    '[Two](b.md#x "title") <a',
    '  href="#own">three</a>',
    '[ref]: c.md#y',
    '[^note]: a footnote, not a link',
    '`[code](nowhere.md)`',
    '~~~',
    '[fenced](nowhere.md)',
    '~~~',
  ].join('\n')
  assert.deepEqual(links(markdown), [
    { target: 'a.md', line: 1 },
    { target: 'https://example.com/b', line: 1 },
    { target: 'b.md#x', line: 2 },
    { target: '#own', line: 2 },
    { target: 'c.md#y', line: 4 },
  ])
})

test('headings finds ATX headings with their level and line, not those in code', () => {
  const markdown = ['# App', '', '## Run it ##', '#not-a-heading', '```sh', '# a comment', '```', '   ### Indented', '####'].join('\n')
  assert.deepEqual(headings(markdown), [
    { level: 1, line: 1, text: 'App' },
    { level: 2, line: 3, text: 'Run it' },
    { level: 3, line: 8, text: 'Indented' },
    { level: 4, line: 9, text: '' },
  ])
})

test('fences finds fenced code blocks with their info string, body and line', () => {
  const markdown = [
    'Text',
    '```sh',
    'echo hi',
    '',
    'echo bye',
    '```',
    '1. A step:',
    '',
    '   ```json ',
    '   {"a": 1}',
    '   ```',
    '~~~~',
    '```',
    '~~~~',
    '``not a fence``',
    '```mermaid',
    'flowchart LR',
  ].join('\n')
  assert.deepEqual(fences(markdown), [
    { info: 'sh', body: 'echo hi\n\necho bye', line: 2 },
    { info: 'json', body: '   {"a": 1}', line: 9 },
    { info: '', body: '```', line: 12 },
    { info: 'mermaid', body: 'flowchart LR', line: 16 },
  ])
})

test('mermaidStructure leaves the ids, shapes, arrows and keywords, not the labels', () => {
  assert.deepEqual(
    mermaidStructure(
      [
        'flowchart LR',
        '  viewer(["Browser"])',
        '',
        '  %% a comment',
        '  subgraph app["App origin: PUBLIC_URL, port 3000"]',
        '    ui["UI and /api<br/>session cookie"]',
        '    plain[Plain text] --> round(Round text)',
        '  end',
        '  viewer -->|"sign in, open a deck"| ui',
        '  spa -.-x|"fetch /api: refused"| ui',
        '  a -->|unquoted| b',
      ].join('\n'),
    ),
    [
      'flowchart LR',
      'viewer([""])',
      'subgraph app[""]',
      'ui[""]',
      'plain[] --> round()',
      'end',
      'viewer -->|| ui',
      'spa -.-x|| ui',
      'a -->|| b',
    ],
  )
  assert.deepEqual(
    mermaidStructure(
      [
        'sequenceDiagram',
        '  participant You as You or an AI agent',
        '  participant Viewer',
        '  actor Admin as The admin',
        '  You->>CLI: publish .',
        '  App-->>Viewer: the page: a frame',
        '  Note over App,Decks: a note',
        '  loop Every minute',
        '  end',
      ].join('\n'),
    ),
    ['sequenceDiagram', 'participant You', 'participant Viewer', 'actor Admin', 'You->>CLI', 'App-->>Viewer', 'Note over App,Decks', 'loop', 'end'],
  )
  assert.deepEqual(mermaidStructure('sequenceDiagram\n  participant Viewer as 見る人'), mermaidStructure('sequenceDiagram\n  participant Viewer'))
})

test('jaImage names the Japanese image of an English one', () => {
  assert.equal(jaImage('docs/assets/demo-en.webp'), 'docs/assets/demo-ja.webp')
  assert.equal(jaImage('docs/assets/hero-list-en-dark.webp'), 'docs/assets/hero-list-ja-dark.webp')
  assert.equal(jaImage('docs/assets/badge-license.svg'), 'docs/assets/badge-license.svg')
  assert.equal(jaImage('docs/assets/token-en.webp?v=2'), 'docs/assets/token-ja.webp?v=2')
  assert.equal(jaImage('docs/assets/open-entry.webp'), 'docs/assets/open-entry.webp')
})

const pair = translations[0]!

test('the translations are README.md and README.ja.md with their configuration tables', () => {
  assert.deepEqual(translations, [{ en: 'README.md', ja: 'README.ja.md', enTable: '## Configuration', jaTable: '## 設定' }])
})

// An English README and a Japanese translation of it with no problem.
const enReadme = [
  '# App',
  '',
  '<img src="docs/assets/badge-license.svg" alt="license: Apache-2.0">',
  '',
  '<picture>',
  '  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-en-dark.webp">',
  '  <img src="docs/assets/hero-en-light.webp" alt="The home screen">',
  '</picture>',
  '',
  '![Animated demo](docs/assets/demo-en.webp)',
  '',
  '## How it works',
  '',
  '```mermaid',
  'flowchart LR',
  '  viewer(["Browser"])',
  '  viewer -->|"sign in"| ui["UI"]',
  '```',
  '',
  '```mermaid',
  'sequenceDiagram',
  '  participant You as You or an AI agent',
  '  participant Viewer',
  '  You->>Viewer: publish .',
  '  Note over Viewer: a note',
  '```',
  '',
  '## Quick start',
  '',
  '1. Start it:',
  '',
  '   ```sh',
  '   docker run -p 3000:3000 app',
  '   ```',
  '',
  '### Then',
  '',
  '## Configuration',
  '',
  'Everything is an environment variable.',
  '',
  '| Variable | Read by | Purpose | Default | Required |',
  '|---|---|---|---|---|',
  '| `PORT` | server | Port of the app. | `3000` | no |',
  '| `DATA_DIR` | server | The data. | `/data` in the image, `./data` for the binary | no |',
  '| `S3_BUCKET` | server | The bucket. | none | with the other `S3_*` |',
  '',
].join('\n')

const jaReadme = [
  '# App',
  '',
  '<img src="docs/assets/badge-license.svg" alt="license: Apache-2.0">',
  '',
  '<picture>',
  '  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-ja-dark.webp">',
  '  <img src="docs/assets/hero-ja-light.webp" alt="ホーム画面">',
  '</picture>',
  '',
  '![動くデモ](docs/assets/demo-ja.webp)',
  '',
  '## 動き',
  '',
  '```mermaid',
  'flowchart LR',
  '  viewer(["ブラウザ"])',
  '  viewer -->|"サインイン"| ui["画面"]',
  '```',
  '',
  '```mermaid',
  'sequenceDiagram',
  '  participant You as あなたか AI エージェント',
  '  participant Viewer as 見る人',
  '  You->>Viewer: 置く',
  '  Note over Viewer: 注記',
  '```',
  '',
  '## すぐに動かす',
  '',
  '1. 起動します:',
  '',
  '   ```sh',
  '   docker run -p 3000:3000 app',
  '   ```',
  '',
  '### そのあと',
  '',
  '## 設定',
  '',
  'すべて環境変数で決めます。',
  '',
  '| 変数 | 読むもの | 用途 | 既定 | 必須 |',
  '|---|---|---|---|---|',
  '| `PORT` | server | アプリのポート。 | `3000` | いいえ |',
  '| `DATA_DIR` | server | データ。 | image では `/data`、バイナリでは `./data` | いいえ |',
  '| `S3_BUCKET` | server | バケット。 | なし | ほかの `S3_*` と一緒に |',
  '',
].join('\n')

// jaReadme with each [from, to] replaced once.
function ja(...edits: [string, string][]): string {
  return edits.reduce((s, [from, to]) => {
    assert.ok(s.includes(from), from)
    return s.replace(from, to)
  }, jaReadme)
}

const jaLine = (text: string) => jaReadme.split('\n').indexOf(text) + 1

test('a translation with the same structure, images, code and table has no parity problems', () => {
  assert.deepEqual(parityProblems(pair, enReadme, jaReadme), [])
  assert.deepEqual(parityProblems(pair, enReadme.replace(/\n/g, '\r\n'), jaReadme), [])
})

test('headings of another level or number are parity problems', () => {
  assert.deepEqual(parityProblems(pair, enReadme, ja(['### そのあと', '## そのあと'])), [
    `README.ja.md:${jaLine('### そのあと')}: heading 4 is level 2 (そのあと), but README.md:36 has level 3 (Then)`,
  ])
  assert.deepEqual(parityProblems(pair, enReadme, ja(['### そのあと\n', ''])), [
    'README.ja.md: 4 headings, but README.md has 5',
    `README.ja.md:${jaLine('## 設定') - 1}: heading 4 is level 2 (設定), but README.md:36 has level 3 (Then)`,
  ])
})

test('a changed command or a missing code block is a parity problem', () => {
  const line = jaLine('   docker run -p 3000:3000 app')
  assert.deepEqual(parityProblems(pair, enReadme, ja(['docker run -p 3000:3000 app', 'docker run -p 8080:3000 app'])), [
    `README.ja.md:${line}: code block 3 has "   docker run -p 8080:3000 app" where README.md:33 has "   docker run -p 3000:3000 app": code is not translated`,
  ])
  assert.deepEqual(parityProblems(pair, enReadme, ja(['```sh', '```shell'])), [
    `README.ja.md:${line - 1}: code block 3 is \`\`\`shell, but README.md:32 has \`\`\`sh`,
  ])
  assert.deepEqual(parityProblems(pair, enReadme, ja(['   ```sh\n   docker run -p 3000:3000 app\n   ```\n', ''])), [
    'README.ja.md: 2 code blocks, but README.md has 3',
  ])
})

test('a Mermaid diagram of another structure is a parity problem; its labels are not', () => {
  assert.deepEqual(parityProblems(pair, enReadme, ja(['viewer -->|"サインイン"| ui', 'viewer -.->|"サインイン"| ui'])), [
    `README.ja.md:17: code block 1, a Mermaid diagram, has "viewer -.->|| ui[\\"\\"]" where README.md:17 has "viewer -->|| ui[\\"\\"]"`,
  ])
  assert.deepEqual(parityProblems(pair, enReadme, ja(['  participant Viewer as 見る人', '  participant Reader as 見る人'])), [
    `README.ja.md:23: code block 2, a Mermaid diagram, has "participant Reader" where README.md:23 has "participant Viewer"`,
  ])
  assert.deepEqual(parityProblems(pair, enReadme, ja(['  Note over Viewer: 注記\n', ''])), [
    `README.ja.md:25: code block 2, a Mermaid diagram, has nothing where README.md:25 has "Note over Viewer"`,
  ])
})

test('a missing, extra or reordered image is a parity problem', () => {
  assert.deepEqual(parityProblems(pair, enReadme, ja(['![動くデモ](docs/assets/demo-ja.webp)', ''])), [
    'README.ja.md: no image docs/assets/demo-ja.webp, which README.md:10 has',
  ])
  assert.deepEqual(parityProblems(pair, enReadme, ja(['![動くデモ](docs/assets/demo-ja.webp)', '![動くデモ](docs/assets/demo-en.webp)'])), [
    'README.ja.md: no image docs/assets/demo-ja.webp, which README.md:10 has',
    'README.ja.md:10: image docs/assets/demo-en.webp is not in README.md',
  ])
  assert.deepEqual(
    parityProblems(pair, enReadme, ja(['![動くデモ](docs/assets/demo-ja.webp)', '![動くデモ](docs/assets/demo-ja.webp) ![余分](docs/assets/extra.webp)'])),
    ['README.ja.md:10: image docs/assets/extra.webp is not in README.md'],
  )
  const badge = '<img src="docs/assets/badge-license.svg" alt="license: Apache-2.0">'
  const demo = '![動くデモ](docs/assets/demo-ja.webp)'
  const reordered = ja([badge, '@@'], [demo, badge], ['@@', demo])
  assert.deepEqual(parityProblems(pair, enReadme, reordered), [
    'README.ja.md:3: image docs/assets/demo-ja.webp is where README.md:3 has docs/assets/badge-license.svg',
  ])
})

test('English alt text in the translation is a parity problem, but not on a badge', () => {
  assert.deepEqual(
    parityProblems(pair, enReadme, ja(['alt="ホーム画面"', 'alt="The home screen in Japanese"'], ['![動くデモ]', '![Animated demo]'])),
    [
      'README.ja.md:7: image docs/assets/hero-ja-light.webp has alt text without Japanese: "The home screen in Japanese"',
      'README.ja.md:10: image docs/assets/demo-ja.webp has alt text without Japanese: "Animated demo"',
    ],
  )
  assert.deepEqual(parityProblems(pair, enReadme, ja(['alt="ホーム画面"', 'alt="slidev-spot のホーム画面"'])), [])
})

test('configuration tables of other variables, order or code are parity problems', () => {
  const [portRow, dataRow] = ['| `PORT` | server | アプリのポート。 | `3000` | いいえ |', '| `DATA_DIR` | server | データ。 | image では `/data`、バイナリでは `./data` | いいえ |']
  const swapped = ja([portRow, '@@'], [dataRow, portRow], ['@@', dataRow])
  const port = jaLine(portRow)
  assert.deepEqual(parityProblems(pair, enReadme, swapped), [`README.ja.md:${port}: row 1 is DATA_DIR, but README.md:44 has PORT`])
  assert.deepEqual(
    parityProblems(pair, enReadme, ja(['| `3000` |', '| `8080` |'], ['バイナリでは `./data`', 'バイナリでは ./data'], ['ほかの `S3_*`', 'ほかの `S3_` 変数'])),
    [
      `README.ja.md:${port}: PORT's Default has \`8080\`, but README.md:44 has \`3000\``,
      `README.ja.md:${port + 1}: DATA_DIR's Default has \`/data\`, but README.md:45 has \`/data\`, \`./data\``,
      `README.ja.md:${port + 2}: S3_BUCKET's Required has \`S3_\`, but README.md:46 has \`S3_*\``,
    ],
  )
  assert.deepEqual(parityProblems(pair, enReadme, ja(['| `S3_BUCKET` | server | バケット。 | なし | ほかの `S3_*` と一緒に |\n', ''])), [
    'README.ja.md, ## 設定: 2 rows, but README.md has 3',
  ])
  assert.deepEqual(parityProblems(pair, enReadme, ja(['## 設定', '## 構成'])), ['README.ja.md: no table under ## 設定, as README.md has under ## Configuration'])
})

test('problems checks the parity of a translation when both documents are in the list', (t) => {
  const root = fixture(t, {
    'README.md': enReadme,
    'README.ja.md': ja(['![動くデモ](docs/assets/demo-ja.webp)', '![Animated demo](docs/assets/demo-ja.webp)']),
    'docs/assets/badge-license.svg': still,
    'docs/assets/hero-en-dark.webp': still,
    'docs/assets/hero-en-light.webp': still,
    'docs/assets/hero-ja-dark.webp': still,
    'docs/assets/hero-ja-light.webp': still,
    'docs/assets/demo-en.webp': still,
    'docs/assets/demo-ja.webp': still,
  })
  assert.deepEqual(problems(root, ['README.md', 'README.ja.md']), [
    'README.ja.md:10: image docs/assets/demo-ja.webp has alt text without Japanese: "Animated demo"',
  ])
  assert.deepEqual(problems(root, ['README.md']), [])
})

test('a repository with nothing wrong has no problems', (t) => {
  assert.deepEqual(problems(fixture(t, clean), docList), [])
})

test('a document in the list that does not exist is a problem', (t) => {
  const root = fixture(t, clean)
  assert.deepEqual(problems(root, [...docList, 'README.ja.md']), ['README.ja.md is missing'])
})

// The problems of the clean repository with README.md's lines appended.
function withReadme(t: TestContext, lines: string[], files: Record<string, string | Buffer> = {}): string[] {
  return problems(fixture(t, { ...clean, ...files, 'README.md': `${clean['README.md']}${lines.join('\n')}\n` }), docList)
}

const at = (k: number) => `README.md:${clean['README.md'].split('\n').length + k}: `

test('images that are missing, external, in data: URLs or without alt text are problems', (t) => {
  assert.deepEqual(
    withReadme(t, [
      '![Gone](docs/assets/gone.webp)',
      '![External](https://example.com/x.png) <img alt="Also" src="//example.com/y.png">',
      '![Inline](data:image/png;base64,AAAA)',
      '<img src="docs/assets/list.webp" alt=" ">',
      '<img src="docs/assets/list.webp">',
      '![](docs/assets/list.webp)',
      '<picture><source srcset="docs/assets/gone-dark.webp"><img alt="x" src="docs/assets/list.webp"></picture>',
      '![A folder](docs/assets)',
      '![Outside](../x.webp)',
    ]),
    [
      `${at(0)}image docs/assets/gone.webp: docs/assets/gone.webp is not a file`,
      `${at(1)}image https://example.com/x.png is an external image: keep it as a file in the repository`,
      `${at(1)}image //example.com/y.png is an external image: keep it as a file in the repository`,
      `${at(2)}an image in a data: URL: keep it as a file in the repository`,
      `${at(3)}image docs/assets/list.webp has no alt text`,
      `${at(4)}image docs/assets/list.webp has no alt text`,
      `${at(5)}image docs/assets/list.webp has no alt text`,
      `${at(6)}image docs/assets/gone-dark.webp: docs/assets/gone-dark.webp is not a file`,
      `${at(7)}image docs/assets: docs/assets is not a file`,
      `${at(8)}image ../x.webp points outside the repository`,
    ],
  )
})

test('a still over 500 KB and a demo over 5 MB are problems; a 600 KB demo is not', (t) => {
  const found = withReadme(t, ['![Big](docs/assets/big.webp)', '![Demo](docs/assets/demo-ja.webp)', '![Fine](docs/assets/demo-en.webp)'], {
    'docs/assets/big.webp': Buffer.alloc(500_001),
    'docs/assets/demo-ja.webp': Buffer.alloc(5_000_001),
  })
  assert.deepEqual(found, [
    `${at(0)}image docs/assets/big.webp: docs/assets/big.webp is 500.0 KB (500001 bytes), over the budget of 500 KB`,
    `${at(1)}image docs/assets/demo-ja.webp: docs/assets/demo-ja.webp is 5.00 MB (5000001 bytes), over the budget of 5 MB`,
  ])
  // A still of exactly the budget, and a demo-*.png (not a demo), at 600 KB.
  const png = withReadme(t, ['![Edge](docs/assets/edge.webp)', '![Png](docs/assets/demo-x.png)'], {
    'docs/assets/edge.webp': Buffer.alloc(500_000),
    'docs/assets/demo-x.png': Buffer.alloc(600_000),
  })
  assert.deepEqual(png, [`${at(1)}image docs/assets/demo-x.png: docs/assets/demo-x.png is 600.0 KB (600000 bytes), over the budget of 500 KB`])
})

test('links to missing files and anchors are problems', (t) => {
  assert.deepEqual(
    withReadme(t, [
      '[Gone](docs/gone.md) [Anchor](docs/guide.md#nowhere) [Own](#nowhere)',
      '[Encoded](docs/guide.md#%E8%A8%AD%E5%AE%9A) [Case](docs/guide.md#Set-up)',
      `[Home](${repoUrl}#nowhere) [Slash](${repoUrl}/#run-it) [Blob](${repoUrl}/blob/main/docs/gone.md)`,
      `[Tree](${repoUrl}/tree/main/docs) [Other repo](${repoUrl}-other#x) [Up](../outside.md)`,
      '<a href="docs/guide.md#missing-id">x</a>',
      '[def]: docs/gone.md',
    ]),
    [
      `${at(0)}link docs/gone.md: docs/gone.md does not exist`,
      `${at(0)}link docs/guide.md#nowhere: docs/guide.md has no anchor #nowhere`,
      `${at(0)}link #nowhere: README.md has no anchor #nowhere`,
      `${at(1)}link docs/guide.md#Set-up: docs/guide.md has no anchor #Set-up`,
      `${at(2)}link ${repoUrl}#nowhere: README.md has no anchor #nowhere`,
      `${at(2)}link ${repoUrl}/#run-it: README.md has no anchor #run-it`,
      `${at(2)}link ${repoUrl}/blob/main/docs/gone.md: docs/gone.md does not exist`,
      `${at(3)}link ../outside.md points outside the repository`,
      `${at(4)}link docs/guide.md#missing-id: docs/guide.md has no anchor #missing-id`,
      `${at(5)}link docs/gone.md: docs/gone.md does not exist`,
    ],
  )
})

test('a link to the repository in the UI sources is checked with its file and line', (t) => {
  const root = fixture(t, {
    ...clean,
    'ui/src/pages/HomePage.vue': [
      '<script setup lang="ts">',
      `const publishDocs = '${repoUrl}#publishing-with-the-cli'`,
      `const gone = "${repoUrl}#publishing-from-the-cli"`,
      '</script>',
      '<template>',
      `  <a href="${repoUrl}/blob/main/docs/guide.md#nowhere">Guide</a>`,
      '</template>',
    ].join('\n'),
    'ui/src/components/deep/links.ts': `export const issues = \`${repoUrl}/issues\`\nexport const gone = \`${repoUrl}/tree/main/gone\`\n`,
  })
  assert.equal(uiSources, 'ui/src')
  assert.deepEqual(problems(root, docList), [
    `ui/src/components/deep/links.ts:2: link ${repoUrl}/tree/main/gone: gone does not exist`,
    `ui/src/pages/HomePage.vue:3: link ${repoUrl}#publishing-from-the-cli: README.md has no anchor #publishing-from-the-cli`,
    `ui/src/pages/HomePage.vue:6: link ${repoUrl}/blob/main/docs/guide.md#nowhere: docs/guide.md has no anchor #nowhere`,
  ])
})

test('node readme-check.ts prints the problems and exits 1, or exits 0', (t) => {
  const all = Object.fromEntries(docs.map((d) => [d, '# Doc\n']))
  const good = fixture(t, all)
  const passed = spawnSync(process.execPath, [script, good], { encoding: 'utf8' })
  assert.equal(passed.status, 0, passed.stdout + passed.stderr)
  assert.equal(passed.stdout, '')
  const bad = fixture(t, { ...all, 'README.md': '# Doc\n\n[Gone](#nowhere)\n' })
  const failed = spawnSync(process.execPath, [script, bad], { encoding: 'utf8' })
  assert.equal(failed.status, 1)
  assert.equal(failed.stdout, 'README.md:3: link #nowhere: README.md has no anchor #nowhere\n')
})

test('the documents of this repository pass', () => {
  assert.deepEqual(problems(repoRoot), [])
})
