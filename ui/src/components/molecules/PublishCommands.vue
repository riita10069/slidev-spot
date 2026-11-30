<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from '../../i18n'
import CodeSnippet from '../atoms/CodeSnippet.vue'

// The shell lines that publish the deck in the current folder to the server
// at origin: the CLI comes from the server itself, never from the npm
// registry, where another package may have the name. token fills the
// second line when the page has one to show (a token just created);
// otherwise the line has a placeholder.
const props = withDefaults(defineProps<{ origin: string; token?: string | null }>(), { token: null })
const { t } = useI18n()

const lines = computed(() => [
  { code: `export SLIDEV_SPOT_URL=${props.origin}`, label: t('publish.copyUrl') },
  { code: `export SLIDEV_SPOT_TOKEN=${props.token || '<token>'}`, label: t('publish.copyToken') },
  { code: `npx ${props.origin}/cli/slidev-spot.tgz publish .`, label: t('publish.copyCommand') },
])
</script>

<template>
  <div class="publish-commands">
    <CodeSnippet v-for="line in lines" :key="line.label" :code="line.code" :copy-label="line.label" />
  </div>
</template>

<style scoped>
.publish-commands {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  width: 100%;
  text-align: left;
}
/* A command can wrap to several lines, which a pill-shaped snippet squeezes
   at its rounded ends. */
.publish-commands :deep(.code-snippet) {
  border-radius: var(--radius-md);
}
/* The token line is about 80 characters: a size smaller keeps it on one row
   beside its button on a wide screen. When a line must wrap, it fills each
   row like a terminal does, instead of breaking at a hyphen in the token
   and leaving a character or two alone, and its next rows hang under the
   command rather than under the "$". */
.publish-commands :deep(.code) {
  padding-left: 1.75ch;
  text-indent: -1.75ch;
  font-size: var(--text-md);
  word-break: break-all;
}
/* On a phone the snippet keeps a command on one scrolling line; these lines
   carry the server's address and a token, which must be seen whole. */
@media (max-width: 40rem) {
  .publish-commands :deep(.code) {
    text-align: left;
    white-space: normal;
    overflow-x: visible;
  }
}
</style>
