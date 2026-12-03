import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import type { Visibility } from '../../api/client'
import { sampleGroups } from '../../test/fake-deck-api'
import VisibilityPicker from './VisibilityPicker.vue'

const priv: Visibility = { level: 'private', groups: [] }

describe('VisibilityPicker', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('marks the saved level and saves only a change', async () => {
    const picker = mount(VisibilityPicker, { props: { visibility: priv, groups: sampleGroups } })
    const levels = picker.findAll('label.level')
    expect(levels.map((l) => l.get('.name').text())).toEqual(['Only me Now', 'Groups', 'Everyone signed in', 'Public'])
    expect(picker.get<HTMLInputElement>('input[value="private"]').element.checked).toBe(true)
    expect(picker.get('button.save').attributes('disabled')).toBeDefined()
    await picker.get('input[value="public"]').setValue(true)
    expect(picker.get('button.save').attributes('disabled')).toBeUndefined()
    await picker.get('form').trigger('submit')
    expect(picker.emitted('save')).toEqual([['public', []]])
  })

  it('shows group checkboxes for groups and sends the ticked ones', async () => {
    const picker = mount(VisibilityPicker, { props: { visibility: priv, groups: sampleGroups } })
    expect(picker.find('fieldset.groups').exists()).toBe(false)
    await picker.get('input[value="groups"]').setValue(true)
    const boxes = picker.findAll('fieldset.groups input[type="checkbox"]')
    expect(boxes).toHaveLength(3)
    await boxes[0]!.setValue(true)
    await boxes[2]!.setValue(true)
    await picker.get('form').trigger('submit')
    expect(picker.emitted('save')).toEqual([['groups', [1, 3]]])
  })

  it('lists a saved group the owner has left, ticked, so it can be unticked', async () => {
    const left = { id: 9, name: 'Old team', source: 'local' as const }
    const picker = mount(VisibilityPicker, {
      props: { visibility: { level: 'groups', groups: [left] }, groups: sampleGroups.slice(0, 1) },
    })
    const labels = picker.findAll('fieldset.groups label')
    expect(labels.map((l) => l.text())).toEqual(['Sales', 'Old team'])
    expect(picker.get<HTMLInputElement>(`input[id$="-group-9"]`).element.checked).toBe(true)
    expect(picker.get('button.save').attributes('disabled')).toBeDefined()
  })

  it('says when there are no groups, or while they load', async () => {
    const picker = mount(VisibilityPicker, { props: { visibility: priv, groups: null } })
    await picker.get('input[value="groups"]').setValue(true)
    expect(picker.get('fieldset.groups [role="status"]').text()).toBe('Loading your groups…')
    await picker.setProps({ groups: [] })
    expect(picker.get('fieldset.groups .note').text()).toBe(
      'You are not in any group yet. An admin can add you to one.',
    )
    await picker.setProps({ groups: null, groupsFailed: true })
    expect(picker.get('fieldset.groups [role="alert"]').text()).toBe('Could not load your groups.')
  })

  it('says the groups failed to load even when the deck has saved groups', async () => {
    const picker = mount(VisibilityPicker, {
      props: { visibility: { level: 'groups', groups: [sampleGroups[0]!] }, groups: null, groupsFailed: true },
    })
    expect(picker.get('fieldset.groups [role="alert"]').text()).toBe('Could not load your groups.')
    expect(picker.findAll('fieldset.groups label').map((l) => l.text())).toEqual(['Sales'])
  })

  it('shows Saved until the choice changes, and an error', async () => {
    const picker = mount(VisibilityPicker, { props: { visibility: priv, groups: [], saved: true } })
    expect(picker.get('[role="status"]').text()).toBe('Saved.')
    await picker.get('input[value="signed_in"]').setValue(true)
    expect(picker.find('[role="status"]').exists()).toBe(false)
    await picker.setProps({ error: 'Choose at least one group you are a member of.' })
    expect(picker.get('[role="alert"]').text()).toBe('Choose at least one group you are a member of.')
  })

  it('speaks Japanese', () => {
    document.documentElement.lang = 'ja'
    const picker = mount(VisibilityPicker, { props: { visibility: priv, groups: [] } })
    expect(picker.get('legend').text()).toBe('見られる人')
    expect(picker.findAll('label.level .name').map((n) => n.text())).toEqual([
      '自分だけ 現在',
      'グループ',
      'ログインした全員',
      '公開',
    ])
  })
})
