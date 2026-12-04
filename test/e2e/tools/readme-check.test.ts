import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { test, type TestContext } from 'node:test'
import { fileURLToPath } from 'node:url'

import { anchors, docs, images, links, problems, repoRoot, repoUrl, slug, uiSources } from './readme-check.ts'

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
