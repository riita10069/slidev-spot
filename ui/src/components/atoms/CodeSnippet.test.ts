import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import CodeSnippet from './CodeSnippet.vue'

describe('CodeSnippet', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
    window.getSelection()?.removeAllRanges()
    delete (document as { execCommand?: unknown }).execCommand
  })

  it('copies the command and says so', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const snippet = mount(CodeSnippet, { props: { code: 'npx slidev-spot publish' } })
    await snippet.find('button').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('npx slidev-spot publish')
    expect(snippet.find('button').text()).toBe('Copied')
  })

  it('selects the command and keeps the copy label when nothing can copy', async () => {
    vi.stubGlobal('navigator', {})
    const snippet = mount(CodeSnippet, {
      props: { code: 'npx slidev-spot publish' },
      attachTo: document.body,
    })
    await snippet.find('button').trigger('click')
    await flushPromises()
    expect(window.getSelection()?.toString()).toBe('npx slidev-spot publish')
    expect(snippet.find('button').text()).toBe('Copy')
    snippet.unmount()
  })

  it('falls back to the legacy copy without the async clipboard', async () => {
    vi.stubGlobal('navigator', {})
    const execCommand = vi.fn().mockReturnValue(true)
    Object.defineProperty(document, 'execCommand', { value: execCommand, configurable: true })
    const snippet = mount(CodeSnippet, {
      props: { code: 'npx slidev-spot publish' },
      attachTo: document.body,
    })
    await snippet.find('button').trigger('click')
    await flushPromises()
    expect(execCommand).toHaveBeenCalledWith('copy')
    expect(snippet.find('button').text()).toBe('Copied')
    snippet.unmount()
  })
})
