<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, errorKey } from '../api/client'
import AppButton from '../components/atoms/AppButton.vue'
import AppHeading from '../components/atoms/AppHeading.vue'
import BrandMark from '../components/atoms/BrandMark.vue'
import FormError from '../components/atoms/FormError.vue'
import SignInForm from '../components/organisms/SignInForm.vue'
import { useI18n } from '../i18n'
import type { MessageKey } from '../i18n/en'
import { afterSignIn, ssoEnabled, ssoStartURL } from '../session'

// The page calls nothing until the form is sent, so a signed-out visit
// makes no request that answers 401.
const { t } = useI18n()
const router = useRouter()
const route = useRoute()
const error = ref<string | null>(null)
const pending = ref(false)

// With SSO set up on the server, its button comes first; it is a plain link
// to the server, which goes on to the identity provider and comes back to
// next.
const sso = ssoEnabled()
const ssoHref = computed(() => ssoStartURL(route.query.next))

// The server sends a failed SSO sign-in back here with ?error=. It shows
// until the form is sent, so there is one message at a time.
// A Map, so a code like "constructor" finds nothing.
const ssoErrors = new Map<unknown, MessageKey>([
  ['sso_failed', 'signin.error.ssoFailed'],
  ['sso_unavailable', 'signin.error.ssoUnavailable'],
])
const ssoErrorKey = ssoErrors.get(route.query.error)
const ssoError = ref(ssoErrorKey ? t(ssoErrorKey) : null)

async function signIn(username: string, password: string) {
  ssoError.value = null
  // The last message stays while the next try is pending, so the form does
  // not jump.
  pending.value = true
  try {
    await api.signIn(username, password)
  } catch (err) {
    error.value = t(errorKey(err))
    pending.value = false
    return
  }
  pending.value = false
  error.value = null
  // Back to the page that asked for the sign-in, or home.
  const next = afterSignIn(route.query.next)
  // An OAuth authorization (an MCP client asking to act for the user) is
  // the server's own page, not one of the UI's routes, so the browser goes
  // there for real.
  if (next.startsWith('/oauth/')) {
    window.location.assign(next)
    return
  }
  await router.replace(next)
}
</script>

<template>
  <div class="sign-in-page">
    <main class="column">
      <div class="brand">
        <BrandMark :size="40" />
        <span class="name">slidev-spot</span>
      </div>
      <section class="card" aria-labelledby="signin-title">
        <AppHeading id="signin-title" :level="1" size="2xl">{{ t('signin.title') }}</AppHeading>
        <p class="lead">{{ t('signin.lead') }}</p>
        <FormError v-if="ssoError" class="sso-error">{{ ssoError }}</FormError>
        <template v-if="sso">
          <AppButton class="sso" :href="ssoHref">{{ t('signin.sso') }}</AppButton>
          <p class="divider"><span>{{ t('signin.or') }}</span></p>
        </template>
        <SignInForm
          :error="error"
          :pending="pending"
          :submit-variant="sso ? 'secondary' : 'primary'"
          @submit="signIn"
        />
      </section>
    </main>
  </div>
</template>

<style scoped>
.sign-in-page {
  display: grid;
  place-items: center;
  min-height: 100vh;
  padding: var(--space-7) var(--space-4);
  background: radial-gradient(
    56rem 28rem at 50% -8rem,
    color-mix(in srgb, var(--color-accent) 12%, transparent),
    transparent
  );
}
.column {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-6);
  width: min(100%, 27rem);
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: var(--space-3);
}
.name {
  font-size: var(--text-xl);
  font-weight: var(--weight-bold);
  letter-spacing: -0.015em;
}
.card {
  width: 100%;
  padding: var(--space-6);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  background: var(--color-surface);
  box-shadow: var(--shadow-raised);
}
.lead {
  margin: var(--space-2) 0 var(--space-6);
  color: var(--color-text-muted);
}
.sso-error {
  margin-bottom: var(--space-5);
}
.sso {
  width: 100%;
  min-height: 3.25rem;
}
/* A rule on each side of the word, so the form below reads as the other
   way in. */
.divider {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  margin: var(--space-5) 0;
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
}
.divider::before,
.divider::after {
  content: '';
  flex: 1;
  height: 1px;
  background: var(--color-border);
}
@media (max-width: 40rem) {
  .sign-in-page {
    padding: var(--space-6) var(--space-4);
  }
  .card {
    padding: var(--space-5);
  }
}
</style>
