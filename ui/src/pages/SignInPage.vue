<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, errorKey } from '../api/client'
import AppHeading from '../components/atoms/AppHeading.vue'
import BrandMark from '../components/atoms/BrandMark.vue'
import SignInForm from '../components/organisms/SignInForm.vue'
import { useI18n } from '../i18n'
import { afterSignIn } from '../session'

// The page calls nothing until the form is sent, so a signed-out visit
// makes no request that answers 401.
const { t } = useI18n()
const router = useRouter()
const route = useRoute()
const error = ref<string | null>(null)
const pending = ref(false)

async function signIn(username: string, password: string) {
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
  await router.replace(afterSignIn(route.query.next))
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
        <SignInForm :error="error" :pending="pending" @submit="signIn" />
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
@media (max-width: 40rem) {
  .sign-in-page {
    padding: var(--space-6) var(--space-4);
  }
  .card {
    padding: var(--space-5);
  }
}
</style>
