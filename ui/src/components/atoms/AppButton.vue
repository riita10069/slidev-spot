<script setup lang="ts">
import { RouterLink } from 'vue-router'

withDefaults(
  defineProps<{
    variant?: 'primary' | 'secondary' | 'danger'
    type?: 'button' | 'submit'
    // With href it is a link that looks like the button: a top-level
    // navigation, such as the SSO sign-in that leaves for the identity
    // provider.
    href?: string
    // With to it is a link to an app page, through the router.
    to?: string
  }>(),
  { variant: 'primary', type: 'button', href: undefined, to: undefined },
)
</script>

<template>
  <RouterLink v-if="to" class="app-button" :class="`variant-${variant}`" :to="to">
    <slot />
  </RouterLink>
  <a v-else-if="href" class="app-button" :class="`variant-${variant}`" :href="href">
    <slot />
  </a>
  <button v-else class="app-button" :class="`variant-${variant}`" :type="type">
    <slot />
  </button>
</template>

<style scoped>
.app-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--space-2);
  min-width: var(--touch-min);
  min-height: var(--control-height);
  padding: 0 var(--space-5);
  border: 1px solid transparent;
  border-radius: var(--radius-full);
  font-size: var(--text-md);
  font-weight: var(--weight-medium);
  text-decoration: none;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--duration-fast) var(--ease-out),
    border-color var(--duration-fast) var(--ease-out),
    transform var(--duration-fast) var(--ease-out);
}
.app-button:active:not(:disabled) {
  transform: scale(0.97);
}
.app-button:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.variant-primary {
  background: var(--color-accent);
  color: var(--color-surface);
}
.variant-primary:hover:not(:disabled) {
  background: color-mix(in srgb, var(--color-accent) 88%, var(--color-text));
}
.variant-secondary {
  background: var(--color-surface);
  border-color: var(--color-border-strong);
  color: var(--color-text);
}
.variant-secondary:hover:not(:disabled) {
  border-color: var(--color-text-subtle);
}
/* Only the step that destroys something is red. */
.variant-danger {
  background: var(--color-error);
  color: var(--color-surface);
}
.variant-danger:hover:not(:disabled) {
  background: color-mix(in srgb, var(--color-error) 88%, var(--color-text));
}
</style>
