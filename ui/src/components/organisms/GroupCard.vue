<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { Group, User } from '../../api/client'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'
import AppHeading from '../atoms/AppHeading.vue'
import AppSelect from '../atoms/AppSelect.vue'
import ConfirmButton from '../molecules/ConfirmButton.vue'

// One group: its members, each with a remove button, a picker of the users
// who are not members yet, and a remove for the whole group. A group from
// the identity provider is read-only: its members come from the IdP at each
// sign-in, so it has none of those controls.
const props = withDefaults(defineProps<{ group: Group; users: User[]; pending?: boolean }>(), {
  pending: false,
})
const emit = defineEmits<{
  remove: [group: Group]
  addMember: [group: Group, user: User]
  removeMember: [group: Group, user: User]
}>()
const { t } = useI18n()

const fromIdp = computed(() => props.group.source === 'idp')
const picked = ref('')
const others = computed(() =>
  props.users.filter((u) => !props.group.members.some((m) => m.id === u.id)),
)
// An SSO account can have the same username as a local one; the label tells
// them apart.
const label = (u: User) => (u.source === 'sso' ? t('admin.users.ssoOption', { name: u.username }) : u.username)
const options = computed(() => others.value.map((u) => ({ value: String(u.id), label: label(u) })))
const pickId = computed(() => `group-${props.group.id}-pick`)

// The pick stays until that user is a member, so a failed add can be sent
// again as it is.
watch(others, (now) => {
  if (picked.value && !now.some((u) => String(u.id) === picked.value)) picked.value = ''
})

function add() {
  const user = others.value.find((u) => String(u.id) === picked.value)
  if (!user || props.pending) return
  emit('addMember', props.group, user)
}
</script>

<template>
  <article class="group-card" :aria-labelledby="`group-${group.id}-name`">
    <div class="head">
      <AppHeading :id="`group-${group.id}-name`" :level="3" size="lg" class="name" tabindex="-1">
        {{ group.name }}
      </AppHeading>
      <span v-if="fromIdp" class="idp">{{ t('admin.groups.fromIdp') }}</span>
      <ConfirmButton
        v-else
        :label="t('admin.removeGroup', { name: group.name })"
        :pending="pending"
        @confirm="emit('remove', group)"
      />
    </div>
    <p v-if="fromIdp" class="hint">{{ t('admin.groups.idpHint') }}</p>
    <h4 class="sub">{{ t('admin.groups.members') }}</h4>
    <TransitionGroup v-if="group.members.length" tag="ul" name="chip" class="members">
      <li v-for="m in group.members" :key="m.id" class="member" :class="{ 'read-only': fromIdp }">
        <span class="member-who">
          <span class="member-name">{{ m.username }}</span>
          <!-- Every member of an IdP group is an SSO account; the tag only
               tells accounts apart in a local group. -->
          <span v-if="m.source === 'sso' && !fromIdp" class="member-sso">{{ t('admin.users.sso') }}</span>
        </span>
        <button
          v-if="!fromIdp"
          type="button"
          class="member-remove"
          :aria-label="t('admin.groups.removeMember', { user: label(m), name: group.name })"
          :disabled="pending"
          @click="emit('removeMember', group, m)"
        >
          <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
            <path d="M6 6l8 8M14 6l-8 8" />
          </svg>
        </button>
      </li>
    </TransitionGroup>
    <p v-else class="none">{{ t('admin.groups.noMembers') }}</p>
    <form v-if="!fromIdp && others.length" class="add" @submit.prevent="add">
      <label class="visually-hidden" :for="pickId">
        {{ t('admin.groups.addMember', { name: group.name }) }}
      </label>
      <div class="pick">
        <AppSelect
          :id="pickId"
          v-model="picked"
          :options="options"
          :placeholder="t('admin.groups.pickUser')"
          :disabled="pending"
        />
      </div>
      <AppButton type="submit" variant="secondary" :disabled="pending || !picked">
        {{ t('admin.groups.add') }}
      </AppButton>
    </form>
    <p v-else-if="!fromIdp" class="none">{{ t('admin.groups.everyoneIn') }}</p>
  </article>
</template>

<style scoped>
.group-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding: var(--space-5);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  background: var(--color-surface);
}
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
}
.name {
  flex: 1 1 8rem;
  min-width: 0;
}
.idp {
  padding: 0.125rem var(--space-3);
  border-radius: var(--radius-full);
  background: color-mix(in srgb, var(--color-accent) 14%, var(--color-surface));
  color: var(--color-accent);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  line-height: 1.5;
  white-space: nowrap;
}
.hint {
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  line-height: 1.5;
}
.sub {
  margin: var(--space-2) 0 0;
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
}
.members {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}
.member {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  min-height: var(--touch-min);
  padding-left: var(--space-4);
  border-radius: var(--radius-full);
  background: var(--color-surface-raised);
}
/* When the chip is narrow, the tag goes under the name before the name
   itself breaks. */
.member-who {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  column-gap: var(--space-2);
  min-width: 0;
  padding: var(--space-1) 0;
}
.member-name {
  word-break: break-all;
  font-weight: var(--weight-medium);
}
.member-sso {
  flex: none;
  white-space: nowrap;
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
}
/* A read-only chip has no remove button, so it needs its own right edge. */
.member.read-only {
  padding-right: var(--space-4);
}
.member-remove {
  display: inline-grid;
  place-items: center;
  width: var(--touch-min);
  height: var(--touch-min);
  border: 0;
  border-radius: var(--radius-full);
  background: transparent;
  color: var(--color-text-subtle);
  cursor: pointer;
  transition:
    background-color var(--duration-fast) var(--ease-out),
    color var(--duration-fast) var(--ease-out);
}
.member-remove:hover:not(:disabled) {
  background: var(--color-border);
  color: var(--color-text);
}
.member-remove:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.member-remove svg {
  width: 1.125rem;
  height: 1.125rem;
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
}
.none {
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
}
.add {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2);
  margin-top: var(--space-2);
}
/* AppSelect passes its attributes to the <select>, so the wrapper is the
   flex item; min-width 0 lets a long username shrink instead of pushing
   the button to the next line. */
.pick {
  flex: 1 1 9rem;
  min-width: 0;
}
.visually-hidden {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}
.chip-enter-active,
.chip-leave-active {
  transition:
    opacity var(--duration-base) var(--ease-out),
    transform var(--duration-base) var(--ease-out);
}
.chip-enter-from,
.chip-leave-to {
  opacity: 0;
  transform: scale(0.92);
}
</style>
