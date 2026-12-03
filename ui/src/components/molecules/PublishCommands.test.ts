import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import PublishCommands from './PublishCommands.vue'

const origin = 'https://spot.example.com'
const lines = (w: ReturnType<typeof mount>) => w.findAll('code .text').map((c) => c.text())

describe('PublishCommands', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
  })

  it('sets the server and a token placeholder, then runs the CLI served by that server', () => {
    const w = mount(PublishCommands, { props: { origin } })
    expect(lines(w)).toEqual([
      'export SLIDEV_SPOT_URL=https://spot.example.com',
      'export SLIDEV_SPOT_TOKEN=<token>',
      'npx https://spot.example.com/cli/slidev-spot.tgz publish .',
    ])
    expect(w.findAll('.prompt')).toHaveLength(3)
    expect(w.html()).not.toContain('npx slidev-spot')
  })

  it('puts a given token in the second line', () => {
    const w = mount(PublishCommands, { props: { origin, token: 'ssp_abc' } })
    expect(lines(w)[1]).toBe('export SLIDEV_SPOT_TOKEN=ssp_abc')
  })

  it('names each copy button in English and Japanese', async () => {
    document.documentElement.lang = 'en'
    const en = mount(PublishCommands, { props: { origin } })
    expect(en.findAll('button.copy').map((b) => b.attributes('aria-label'))).toEqual([
      'Copy the line that sets the server address',
      'Copy the line that sets the token',
      'Copy the publish command',
    ])
    document.documentElement.lang = 'ja'
    const ja = mount(PublishCommands, { props: { origin } })
    expect(ja.findAll('button.copy').map((b) => b.attributes('aria-label'))).toEqual([
      'サーバーの URL を設定する行をコピー',
      'トークンを設定する行をコピー',
      '置くコマンドをコピー',
    ])
  })

  it('copies the line whose button was pressed', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const w = mount(PublishCommands, { props: { origin } })
    await w.findAll('button.copy')[2]!.trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('npx https://spot.example.com/cli/slidev-spot.tgz publish .')
  })
})
