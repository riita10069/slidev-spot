<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from '../../i18n'
import AppButton from './AppButton.vue'

// prompt shows the shell's "$" before a command; a value to paste (a
// token) has none. copyLabel names the copy button for screen readers when
// "Copy" alone would not say what it copies.
const props = withDefaults(defineProps<{ code: string; prompt?: boolean; copyLabel?: string }>(), {
  prompt: true,
  copyLabel: undefined,
})
const { t } = useI18n()

const copied = ref(false)
const codeEl = ref<HTMLElement>()
let timer: ReturnType<typeof setTimeout> | undefined

async function writeClipboard(): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(props.code)
    return true
  } catch {
    // No async clipboard (a plain-http origin or a denied permission): select
    // the command so the copy shortcut works, and try the legacy copy.
    const text = codeEl.value?.querySelector('.text')
    const selection = window.getSelection()
    if (!text || !selection) return false
    selection.selectAllChildren(text)
    return document.execCommand?.('copy') ?? false
  }
}

async function copy() {
  if (!(await writeClipboard())) return
  copied.value = true
  clearTimeout(timer)
  timer = setTimeout(() => (copied.value = false), 1600)
}

onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <div class="code-snippet">
    <code ref="codeEl" class="code"
      ><span v-if="prompt" class="prompt" aria-hidden="true">$</span><span class="text">{{ code }}</span></code
    >
    <AppButton variant="secondary" class="copy" :aria-label="copied ? undefined : copyLabel" @click="copy">
      <Transition name="swap" mode="out-in">
        <span v-if="copied" key="copied" class="copied">{{ t('code.copied') }}</span>
        <span v-else key="copy">{{ t('code.copy') }}</span>
      </Transition>
    </AppButton>
  </div>
</template>

<style scoped>
.code-snippet {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  max-width: 100%;
  padding: var(--space-2) var(--space-2) var(--space-2) var(--space-5);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-full);
  background: var(--color-surface-raised);
}
.code {
  flex: 1;
  min-width: 0;
  font-family: var(--font-mono);
  font-size: var(--text-lg);
  color: var(--color-text);
  overflow-wrap: anywhere;
}
.text {
  user-select: all;
}
.prompt {
  margin-right: 0.75ch;
  color: var(--color-text-subtle);
  user-select: none;
}
.copied {
  color: var(--color-success);
}
/* On a phone the command and the button do not fit on one row; wrapping the
   command split "slidev-spot" at the hyphen. Stack them instead and keep the
   command on one line. */
@media (max-width: 40rem) {
  .code-snippet {
    flex-direction: column;
    align-items: stretch;
    gap: var(--space-2);
    padding: var(--space-3);
    border-radius: var(--radius-lg);
  }
  .code {
    padding: var(--space-2) 0;
    font-size: var(--text-md);
    text-align: center;
    white-space: nowrap;
    overflow-x: auto;
  }
}
.swap-enter-active,
.swap-leave-active {
  transition:
    opacity var(--duration-fast) var(--ease-out),
    transform var(--duration-fast) var(--ease-out);
}
.swap-enter-from {
  opacity: 0;
  transform: translateY(4px);
}
.swap-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
