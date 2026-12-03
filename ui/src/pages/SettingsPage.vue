<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'
import {
  api,
  ApiError,
  mcpClientErrorKey,
  tokenErrorKey,
  type ApiToken,
  type CreatedApiToken,
  type McpClient,
} from '../api/client'
import AppHeading from '../components/atoms/AppHeading.vue'
import CodeSnippet from '../components/atoms/CodeSnippet.vue'
import FormError from '../components/atoms/FormError.vue'
import StatusMessage from '../components/atoms/StatusMessage.vue'
import PublishCommands from '../components/molecules/PublishCommands.vue'
import UserMenu from '../components/molecules/UserMenu.vue'
import AppHeader from '../components/organisms/AppHeader.vue'
import McpClientList from '../components/organisms/McpClientList.vue'
import TokenCreateForm from '../components/organisms/TokenCreateForm.vue'
import TokenList from '../components/organisms/TokenList.vue'
import PageLayout from '../components/templates/PageLayout.vue'
import { useI18n } from '../i18n'
import { currentUser, useSignOut } from '../session'

// The signed-in user's own settings: the personal API tokens that the CLI
// and AI agents use, the MCP clients they allowed and the URL that connects
// one, and the lines that publish with a token. A new token is shown once,
// in its callout and in those lines; the list never has it.
const { t } = useI18n()
const origin = window.location.origin
const { signingOut, signOutFailed, signOut } = useSignOut()

const tokens = ref<ApiToken[]>([])
const loading = ref(true)
const loadFailed = ref(false)
// The one line that says how the last revoke went.
const notice = ref<{ ok: boolean; text: string } | null>(null)
const pending = ref<number[]>([])

const form = ref<InstanceType<typeof TokenCreateForm> | null>(null)
const formError = ref<string | null>(null)
const creating = ref(false)
const created = ref<CreatedApiToken | null>(null)

// Bumped by every change this page makes, so a list read that started
// before one is read again instead of undoing it.
let changes = 0

async function load() {
  let seen: number
  do {
    seen = changes
    try {
      const list = await api.listTokens()
      if (seen === changes) {
        tokens.value = list
        loadFailed.value = false
      }
    } catch {
      if (seen === changes) loadFailed.value = true
    }
  } while (seen !== changes)
  loading.value = false
}

// The MCP clients the user allowed, with their own state, so a failure to
// read one list never hides the other.
const mcpUrl = `${origin}/mcp`
const clients = ref<McpClient[]>([])
const clientsLoading = ref(true)
const clientsLoadFailed = ref(false)
const clientsNotice = ref<{ ok: boolean; text: string } | null>(null)
const clientsPending = ref<string[]>([])
let clientChanges = 0

async function loadClients() {
  let seen: number
  do {
    seen = clientChanges
    try {
      const list = await api.listMcpClients()
      if (seen === clientChanges) {
        clients.value = list
        clientsLoadFailed.value = false
      }
    } catch {
      if (seen === clientChanges) clientsLoadFailed.value = true
    }
  } while (seen !== clientChanges)
  clientsLoading.value = false
}

onMounted(() => Promise.all([load(), loadClients()]))

async function create(name: string) {
  creating.value = true
  try {
    const token = await api.createToken(name)
    changes++
    const listed = { id: token.id, name: token.name, createdAt: token.createdAt }
    tokens.value = [listed, ...tokens.value.filter((x) => x.id !== token.id)]
    created.value = token
    formError.value = null
    notice.value = null
    form.value?.reset()
  } catch (err) {
    formError.value = t(tokenErrorKey(err))
  } finally {
    creating.value = false
  }
}

async function revoke(token: ApiToken) {
  pending.value = [...pending.value, token.id]
  try {
    await api.revokeToken(token.id)
    changes++
    tokens.value = tokens.value.filter((x) => x.id !== token.id)
    if (created.value?.id === token.id) created.value = null
    notice.value = { ok: true, text: t('settings.tokens.revoked', { name: token.name }) }
    // The pressed button is gone; focus goes to the list heading.
    await nextTick()
    document.getElementById('settings-tokens-list')?.focus()
  } catch (err) {
    notice.value = { ok: false, text: t(tokenErrorKey(err)) }
    // Already revoked elsewhere (another tab, the CLI): the list is out of date.
    if (err instanceof ApiError && err.code === 'not_found') {
      changes++
      await load()
    }
  } finally {
    pending.value = pending.value.filter((x) => x !== token.id)
  }
}

async function revokeClient(client: McpClient) {
  clientsPending.value = [...clientsPending.value, client.id]
  try {
    await api.revokeMcpClient(client.id)
    clientChanges++
    clients.value = clients.value.filter((x) => x.id !== client.id)
    clientsNotice.value = { ok: true, text: t('settings.mcp.revoked', { name: client.name }) }
    await nextTick()
    document.getElementById('settings-mcp-list')?.focus()
  } catch (err) {
    clientsNotice.value = { ok: false, text: t(mcpClientErrorKey(err)) }
    // Already revoked elsewhere (another tab): the list is out of date.
    if (err instanceof ApiError && err.code === 'not_found') {
      clientChanges++
      await loadClients()
    }
  } finally {
    clientsPending.value = clientsPending.value.filter((x) => x !== client.id)
  }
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
    <AppHeading :level="1" size="3xl" class="title">{{ t('settings.title') }}</AppHeading>
    <section class="section" aria-labelledby="settings-tokens-title">
      <AppHeading id="settings-tokens-title" :level="2" size="xl" class="section-title">
        {{ t('settings.tokens.title') }}
      </AppHeading>
      <p class="lead">{{ t('settings.tokens.lead') }}</p>
      <div class="notice" aria-live="polite">
        <Transition name="notice" mode="out-in">
          <StatusMessage v-if="notice?.ok" :key="notice.text">{{ notice.text }}</StatusMessage>
          <FormError v-else-if="notice" :key="notice.text">{{ notice.text }}</FormError>
        </Transition>
      </div>
      <p v-if="loading" class="loading">{{ t('settings.tokens.loading') }}</p>
      <FormError v-else-if="loadFailed">{{ t('error.generic') }}</FormError>
      <div v-else class="panel">
        <div class="card list">
          <AppHeading id="settings-tokens-list" :level="3" size="lg" class="card-title" tabindex="-1">
            {{ t('settings.tokens.list') }}
          </AppHeading>
          <TokenList :tokens="tokens" :pending-ids="pending" @revoke="revoke" />
        </div>
        <div class="card form">
          <AppHeading :level="3" size="lg" class="card-title">{{ t('settings.tokens.create') }}</AppHeading>
          <TokenCreateForm
            ref="form"
            :error="formError"
            :pending="creating"
            :created="created"
            @submit="create"
            @dismiss="created = null"
          />
        </div>
      </div>
    </section>
    <section class="section mcp" aria-labelledby="settings-mcp-title">
      <AppHeading id="settings-mcp-title" :level="2" size="xl" class="section-title">
        {{ t('settings.mcp.title') }}
      </AppHeading>
      <p class="lead">{{ t('settings.mcp.lead') }}</p>
      <div class="card server">
        <AppHeading :level="3" size="lg" class="card-title">{{ t('settings.mcp.server') }}</AppHeading>
        <p class="hint">{{ t('settings.mcp.serverHint') }}</p>
        <CodeSnippet :code="mcpUrl" :prompt="false" :copy-label="t('settings.mcp.copyUrl')" />
      </div>
      <div class="notice" aria-live="polite">
        <Transition name="notice" mode="out-in">
          <StatusMessage v-if="clientsNotice?.ok" :key="clientsNotice.text">{{ clientsNotice.text }}</StatusMessage>
          <FormError v-else-if="clientsNotice" :key="clientsNotice.text">{{ clientsNotice.text }}</FormError>
        </Transition>
      </div>
      <p v-if="clientsLoading" class="loading">{{ t('settings.mcp.loading') }}</p>
      <FormError v-else-if="clientsLoadFailed">{{ t('error.generic') }}</FormError>
      <div v-else class="card list">
        <AppHeading id="settings-mcp-list" :level="3" size="lg" class="card-title" tabindex="-1">
          {{ t('settings.mcp.list') }}
        </AppHeading>
        <McpClientList :clients="clients" :pending-ids="clientsPending" @revoke="revokeClient" />
      </div>
    </section>
    <section class="section publish" aria-labelledby="settings-publish-title">
      <AppHeading id="settings-publish-title" :level="2" size="xl" class="section-title">
        {{ t('settings.publish.title') }}
      </AppHeading>
      <p class="lead">{{ t('settings.publish.lead') }}</p>
      <div class="card commands">
        <PublishCommands :origin="origin" :token="created?.token" />
      </div>
    </section>
  </PageLayout>
</template>

<style scoped>
.block {
  margin-bottom: var(--space-5);
}
.title {
  margin-bottom: var(--space-6);
}
.section-title {
  margin-bottom: var(--space-2);
}
.lead {
  max-width: 40rem;
  color: var(--color-text-muted);
}
.notice {
  min-height: var(--space-5);
  margin: var(--space-4) 0;
}
.loading {
  color: var(--color-text-subtle);
}
.mcp,
.publish {
  margin-top: var(--space-8);
}
.mcp .lead {
  margin-bottom: var(--space-5);
}
.server .card-title {
  margin-bottom: var(--space-2);
}
.hint {
  max-width: 40rem;
  margin-bottom: var(--space-4);
  color: var(--color-text-muted);
  line-height: 1.5;
}
/* The URL is the server's address, to be seen whole: on a phone it wraps
   instead of scrolling on one line. */
@media (max-width: 40rem) {
  .server :deep(.code) {
    text-align: left;
    white-space: normal;
    overflow-x: visible;
  }
}
.publish .lead {
  margin-bottom: var(--space-5);
}
/* The list is the main thing; the form sits beside it on wide screens and
   above it on narrow ones. */
.panel {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 26rem);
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
/* The list heading takes focus only from script, after a revoke. */
.card-title:focus {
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
