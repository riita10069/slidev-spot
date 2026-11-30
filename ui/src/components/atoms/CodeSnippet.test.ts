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
    const snippet = mount(CodeSnippet, { props: { code: 'tar -czf dist.tgz -C dist .' } })
    await snippet.find('button').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('tar -czf dist.tgz -C dist .')
    expect(snippet.find('button').text()).toBe('Copied')
  })

  it('selects the command and keeps the copy label when nothing can copy', async () => {
    vi.stubGlobal('navigator', {})
    const snippet = mount(CodeSnippet, {
      props: { code: 'tar -czf dist.tgz -C dist .' },
      attachTo: document.body,
    })
    await snippet.find('button').trigger('click')
    await flushPromises()
    expect(window.getSelection()?.toString()).toBe('tar -czf dist.tgz -C dist .')
    expect(snippet.find('button').text()).toBe('Copy')
    snippet.unmount()
  })

  it('falls back to the legacy copy without the async clipboard', async () => {
    vi.stubGlobal('navigator', {})
    const execCommand = vi.fn().mockReturnValue(true)
    Object.defineProperty(document, 'execCommand', { value: execCommand, configurable: true })
    const snippet = mount(CodeSnippet, {
      props: { code: 'tar -czf dist.tgz -C dist .' },
      attachTo: document.body,
    })
    await snippet.find('button').trigger('click')
    await flushPromises()
    expect(execCommand).toHaveBeenCalledWith('copy')
    expect(snippet.find('button').text()).toBe('Copied')
    snippet.unmount()
  })

  it('shows the shell prompt unless told not to, and names the copy button', () => {
    expect(mount(CodeSnippet, { props: { code: 'ls' } }).find('.prompt').exists()).toBe(true)
    const token = mount(CodeSnippet, { props: { code: 'ssp_x', prompt: false, copyLabel: 'Copy the token' } })
    expect(token.find('.prompt').exists()).toBe(false)
    expect(token.get('.code').text()).toBe('ssp_x')
    expect(token.get('button').attributes('aria-label')).toBe('Copy the token')
  })

  it('names the copy button "Copied" once it has copied', async () => {
    vi.stubGlobal('navigator', { clipboard: { writeText: vi.fn().mockResolvedValue(undefined) } })
    const token = mount(CodeSnippet, { props: { code: 'ssp_x', prompt: false, copyLabel: 'Copy the token' } })
    await token.get('button').trigger('click')
    await flushPromises()
    expect(token.get('button').attributes('aria-label')).toBeUndefined()
    expect(token.get('button').text()).toBe('Copied')
  })
})
