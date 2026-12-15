<script setup lang="ts">
import { computed } from 'vue'
import { parseMarkdownBlocks } from '@/utils/markdown'

const props = defineProps<{ text: string }>()
const blocks = computed(() => parseMarkdownBlocks(props.text))
</script>

<template>
  <div class="ai-markdown space-y-1.5">
    <template v-for="(block, blockIndex) in blocks" :key="blockIndex">
      <pre
        v-if="block.type === 'code'"
        class="mono overflow-x-auto rounded-lg border border-white/10 bg-black/50 p-2.5 text-[12px] leading-relaxed whitespace-pre"
      >{{ block.text }}</pre>

      <component
        :is="'h' + block.level"
        v-else-if="block.type === 'heading'"
        class="text-[13.5px] font-bold leading-snug"
      >
        <template v-for="(token, tokenIndex) in block.tokens" :key="tokenIndex">
          <code v-if="token.type === 'code'" class="mono rounded bg-black/40 px-1 py-0.5 text-[12px]">{{ token.text }}</code>
          <strong v-else-if="token.type === 'strong'">{{ token.text }}</strong>
          <span v-else>{{ token.text }}</span>
        </template>
      </component>

      <ul v-else-if="block.type === 'list'" class="list-disc space-y-1 pl-5">
        <li v-for="(item, itemIndex) in block.items" :key="itemIndex" class="break-words">
          <template v-for="(token, tokenIndex) in item" :key="tokenIndex">
            <code v-if="token.type === 'code'" class="mono rounded bg-black/40 px-1 py-0.5 text-[12px]">{{ token.text }}</code>
            <strong v-else-if="token.type === 'strong'">{{ token.text }}</strong>
            <span v-else>{{ token.text }}</span>
          </template>
        </li>
      </ul>

      <p v-else class="whitespace-pre-wrap break-words">
        <template v-for="(token, tokenIndex) in block.tokens" :key="tokenIndex">
          <code v-if="token.type === 'code'" class="mono rounded bg-black/40 px-1 py-0.5 text-[12px]">{{ token.text }}</code>
          <strong v-else-if="token.type === 'strong'">{{ token.text }}</strong>
          <span v-else>{{ token.text }}</span>
        </template>
      </p>
    </template>
  </div>
</template>
