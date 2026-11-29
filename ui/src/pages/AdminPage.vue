<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { adminErrorKey, api, ApiError, type Group, type Role, type User } from '../api/client'
import AppHeading from '../components/atoms/AppHeading.vue'
import FormError from '../components/atoms/FormError.vue'
import StatusMessage from '../components/atoms/StatusMessage.vue'
import SegmentedTabs from '../components/molecules/SegmentedTabs.vue'
import UserMenu from '../components/molecules/UserMenu.vue'
import AppHeader from '../components/organisms/AppHeader.vue'
import GroupCreateForm from '../components/organisms/GroupCreateForm.vue'
import GroupList from '../components/organisms/GroupList.vue'
import UserCreateForm from '../components/organisms/UserCreateForm.vue'
import UserList from '../components/organisms/UserList.vue'
import PageLayout from '../components/templates/PageLayout.vue'
import { useI18n } from '../i18n'
import type { MessageKey } from '../i18n/en'
import { currentUser, useSignOut } from '../session'

// The admin screen: users on one tab, groups on the other. Every change
// goes to the API and then shows what happened in one line under the tabs.
type Tab = 'users' | 'groups'

const { t } = useI18n()
const { signingOut, signOutFailed, signOut } = useSignOut()

const tab = ref<Tab>('users')
const tabs = computed(() => [
  { value: 'users' as const, label: t('admin.tab.users') },
  { value: 'groups' as const, label: t('admin.tab.groups') },
])

const users = ref<User[]>([])
const groups = ref<Group[]>([])
const loading = ref(true)
const loadFailed = ref(false)

// The one line that says how the last change went.
const notice = ref<{ ok: boolean; text: string } | null>(null)
// The rows with a request in flight; each row waits for its own.
const pendingUsers = ref<number[]>([])
const pendingGroups = ref<number[]>([])

async function busy(list: typeof pendingUsers, id: number, run: () => Promise<void>) {
  list.value = [...list.value, id]
  try {
    await run()
  } finally {
    list.value = list.value.filter((x) => x !== id)
  }
}

// After a removal the pressed button is gone; focus goes to a heading that
// stays, so the keyboard keeps its place.
async function focus(id: string) {
  await nextTick()
  document.getElementById(id)?.focus()
}

const userForm = ref<InstanceType<typeof UserCreateForm> | null>(null)
const userError = ref<string | null>(null)
const creatingUser = ref(false)
const groupForm = ref<InstanceType<typeof GroupCreateForm> | null>(null)
const groupError = ref<string | null>(null)
const creatingGroup = ref(false)

async function load() {
  try {
    const [u, g] = await Promise.all([api.listUsers(), api.listGroups()])
    users.value = u
    groups.value = g
    loadFailed.value = false
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(load)

function done(key: MessageKey, vars: Record<string, string>) {
  notice.value = { ok: true, text: t(key, vars) }
}

// failed shows the error; when it means the lists are out of date
// (something already gone, the last admin), they are read again.
// If the reload took away or disabled the pressed button, focus goes to the
// list heading, as after a removal.
async function failed(err: unknown) {
  notice.value = { ok: false, text: t(adminErrorKey(err)) }
  if (err instanceof ApiError && (err.code === 'not_found' || err.code === 'last_admin')) {
    await load()
    await nextTick()
    const active = document.activeElement
    if (!active || active === document.body) {
      await focus(tab.value === 'users' ? 'admin-users-title' : 'admin-groups-title')
    }
  }
}

function switchTab(next: Tab) {
  tab.value = next
  notice.value = null
}

async function createUser(username: string, password: string, role: Role) {
  creatingUser.value = true
  try {
    const user = await api.createUser(username, password, role)
    users.value = [...users.value, user]
    userError.value = null
    userForm.value?.reset()
    done('admin.users.created', { name: user.username })
  } catch (err) {
    userError.value = t(adminErrorKey(err))
    notice.value = null
  } finally {
    creatingUser.value = false
  }
}

async function removeUser(user: User) {
  await busy(pendingUsers, user.id, async () => {
    try {
      await api.deleteUser(user.id)
    } catch (err) {
      await failed(err)
      return
    }
    users.value = users.value.filter((u) => u.id !== user.id)
    groups.value = groups.value.map((g) => ({ ...g, members: g.members.filter((m) => m.id !== user.id) }))
    done('admin.users.removed', { name: user.username })
    await focus('admin-users-title')
  })
}

async function createGroup(name: string) {
  creatingGroup.value = true
  try {
    const group = await api.createGroup(name)
    groups.value = [...groups.value, group]
    groupError.value = null
    groupForm.value?.reset()
    done('admin.groups.created', { name: group.name })
  } catch (err) {
    groupError.value = t(adminErrorKey(err))
    notice.value = null
  } finally {
    creatingGroup.value = false
  }
}

async function removeGroup(group: Group) {
  await busy(pendingGroups, group.id, async () => {
    try {
      await api.deleteGroup(group.id)
    } catch (err) {
      await failed(err)
      return
    }
    groups.value = groups.value.filter((g) => g.id !== group.id)
    done('admin.groups.removed', { name: group.name })
    await focus('admin-groups-title')
  })
}

function setMembers(id: number, members: (current: User[]) => User[]) {
  groups.value = groups.value.map((g) => (g.id === id ? { ...g, members: members(g.members) } : g))
}

async function addMember(group: Group, user: User) {
  await busy(pendingGroups, group.id, async () => {
    try {
      await api.addMember(group.id, user.id)
    } catch (err) {
      await failed(err)
      return
    }
    setMembers(group.id, (ms) =>
      [...ms.filter((m) => m.id !== user.id), user].sort((a, b) => a.username.localeCompare(b.username)),
    )
    done('admin.groups.memberAdded', { user: user.username, name: group.name })
  })
}

async function removeMember(group: Group, user: User) {
  await busy(pendingGroups, group.id, async () => {
    try {
      await api.removeMember(group.id, user.id)
    } catch (err) {
      await failed(err)
      return
    }
    setMembers(group.id, (ms) => ms.filter((m) => m.id !== user.id))
    done('admin.groups.memberRemoved', { user: user.username, name: group.name })
    await focus(`group-${group.id}-name`)
  })
}
</script>

<template>
  <PageLayout>
    <template #header>
      <AppHeader>
        <UserMenu
          v-if="currentUser"
          :username="currentUser.username"
          :is-admin="currentUser.role === 'admin'"
          :pending="signingOut"
          @sign-out="signOut"
        />
      </AppHeader>
    </template>
    <FormError v-if="signOutFailed" class="block">{{ t('session.signOutFailed') }}</FormError>
    <AppHeading :level="1" size="3xl" class="title">{{ t('admin.title') }}</AppHeading>
    <p class="lead">{{ t('admin.lead') }}</p>
    <SegmentedTabs
      :model-value="tab"
      :tabs="tabs"
      :label="t('admin.tabs')"
      id-prefix="admin"
      class="tabs"
      @update:model-value="switchTab"
    />
    <div class="notice" aria-live="polite">
      <Transition name="notice" mode="out-in">
        <StatusMessage v-if="notice?.ok" :key="notice.text">{{ notice.text }}</StatusMessage>
        <FormError v-else-if="notice" :key="notice.text">{{ notice.text }}</FormError>
      </Transition>
    </div>
    <p v-if="loading" class="loading">{{ t('admin.loading') }}</p>
    <FormError v-else-if="loadFailed">{{ t('error.generic') }}</FormError>
    <template v-else>
      <section
        v-if="tab === 'users'"
        id="admin-panel-users"
        class="panel"
        role="tabpanel"
        aria-labelledby="admin-tab-users"
      >
        <div class="card list">
          <AppHeading id="admin-users-title" :level="2" size="lg" class="card-title" tabindex="-1">
            {{ t('admin.users.list') }}
          </AppHeading>
          <UserList
            :users="users"
            :current-user-id="currentUser?.id ?? null"
            :pending-ids="pendingUsers"
            @remove="removeUser"
          />
        </div>
        <div class="card form">
          <AppHeading :level="2" size="lg" class="card-title">{{ t('admin.users.create') }}</AppHeading>
          <UserCreateForm ref="userForm" :error="userError" :pending="creatingUser" @submit="createUser" />
        </div>
      </section>
      <section
        v-else
        id="admin-panel-groups"
        class="panel"
        role="tabpanel"
        aria-labelledby="admin-tab-groups"
      >
        <div class="list">
          <AppHeading id="admin-groups-title" :level="2" size="lg" class="card-title" tabindex="-1">
            {{ t('admin.groups.list') }}
          </AppHeading>
          <GroupList
            :groups="groups"
            :users="users"
            :pending-ids="pendingGroups"
            @remove="removeGroup"
            @add-member="addMember"
            @remove-member="removeMember"
          />
        </div>
        <div class="card form">
          <AppHeading :level="2" size="lg" class="card-title">{{ t('admin.groups.create') }}</AppHeading>
          <GroupCreateForm ref="groupForm" :error="groupError" :pending="creatingGroup" @submit="createGroup" />
        </div>
      </section>
    </template>
  </PageLayout>
</template>

<style scoped>
.block {
  margin-bottom: var(--space-5);
}
.title {
  margin-bottom: var(--space-3);
}
.lead {
  max-width: 40rem;
  margin-bottom: var(--space-6);
  color: var(--color-text-muted);
}
.notice {
  min-height: var(--space-5);
  margin: var(--space-4) 0;
}
.loading {
  color: var(--color-text-subtle);
}
/* The list is the main thing; the form sits beside it on wide screens and
   above it on narrow ones. */
.panel {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 24rem);
  align-items: start;
  gap: var(--space-5);
}
.card {
  padding: var(--space-5) var(--space-6);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  background: var(--color-surface);
  box-shadow: var(--shadow-raised);
}
.card-title {
  margin-bottom: var(--space-4);
}
/* Headings take focus only from script, after a removal. */
.card-title:focus,
:deep(.group-card h3:focus) {
  outline: none;
}
@media (max-width: 56rem) {
  .panel {
    grid-template-columns: minmax(0, 1fr);
  }
  .form {
    order: -1;
  }
}
@media (max-width: 40rem) {
  .card {
    padding: var(--space-4);
  }
}
.notice-enter-active,
.notice-leave-active {
  transition:
    opacity var(--duration-base) var(--ease-out),
    transform var(--duration-base) var(--ease-out);
}
.notice-enter-from,
.notice-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
