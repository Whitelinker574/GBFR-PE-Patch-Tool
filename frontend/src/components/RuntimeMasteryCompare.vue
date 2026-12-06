<script setup>
import { computed, onBeforeUnmount, onDeactivated, ref, watch } from 'vue'
import { LoadoutRuntimeMastery } from '../../wailsjs/go/backend/App'
import { language } from '../i18n'
import { compareMasteryNodes } from '../runtimeMasteryCompare'

const props = defineProps({ character: String, savePath: String, draftHashes: Array, catalog: Map })
const tx = (zh, en) => language.value === 'en' ? en : zh
const readout = ref(null), busy = ref(false), error = ref('')
let epoch = 0
function clear() { epoch++; readout.value = null; busy.value = false; error.value = '' }
watch(() => [props.character, props.savePath, language.value], clear, { flush: 'sync' })
onDeactivated(clear)
onBeforeUnmount(clear)
async function read() {
  if (busy.value || !props.character) return
  clear()
  const ticket = epoch
  busy.value = true
  try {
    const result = await LoadoutRuntimeMastery(props.character)
    if (ticket !== epoch) return
    if (!Array.isArray(result?.nodes) || !result.nodes.length || result.stableReads !== 3 ||
        result.characterHash !== props.character.replace(/^0x/i, '').toUpperCase()) throw new Error(tx('未取得所选角色的稳定专精记录', 'No stable mastery record for the selected character'))
    readout.value = result
  } catch (e) {
    if (ticket === epoch) error.value = String(e)
  } finally { if (ticket === epoch) busy.value = false }
}
const diff = computed(() => readout.value && compareMasteryNodes(readout.value.nodes, props.draftHashes, props.catalog))
const sections = computed(() => diff.value ? [
  [tx('仅当前游戏有', 'In game only'), diff.value.liveOnly],
  [tx('仅当前草稿有', 'In draft only'), diff.value.draftOnly],
] : [])
</script>

<template>
  <section class="mastery-compare ui-card ui-panel is-compact">
    <div class="ui-split">
      <div><strong>{{ tx('游戏中的专精', 'In-game mastery') }}</strong><p class="ui-section-copy">{{ tx('与当前草稿逐节点对照，不会覆盖草稿或写入存档。', 'Compare with this draft, without changing it or writing the save.') }}</p></div>
      <button type="button" class="ui-btn is-sm" :disabled="busy || !character" @click="read">{{ busy ? tx('正在读取…', 'Reading…') : tx('读取并对比专精', 'Read and compare mastery') }}</button>
    </div>
    <p v-if="error" class="ui-hint" role="alert">{{ error }}</p>
    <template v-if="diff">
      <p role="status">MLv{{ readout.masterLevel }} · {{ tx(`游戏 ${diff.liveCount} 个 · 草稿 ${diff.draftCount} 个 · 相同 ${diff.matched} 个`, `Game: ${diff.liveCount} · Draft: ${diff.draftCount} · Matched: ${diff.matched}`) }}</p>
      <template v-for="[label, nodes] in sections" :key="label">
        <div v-if="nodes.length"><strong>{{ label }}</strong><ul><li v-for="(node, i) in nodes" :key="i">{{ node.rankLabel || node.rank }} {{ node.name }} {{ node.desc }} <code>{{ node.hash }}</code></li></ul></div>
      </template>
      <details><summary>{{ tx('查看全部游戏节点', 'Show all in-game nodes') }}</summary><ul><li v-for="node in readout.nodes" :key="node.hash">{{ node.rankLabel || node.rank }} {{ node.name }} {{ node.desc }} <code>{{ node.hash }}</code></li></ul></details>
    </template>
  </section>
</template>

<style scoped>
.mastery-compare .ui-split { flex-wrap:wrap; }
.mastery-compare p { margin:var(--space-2) 0; }
.mastery-compare ul { margin:var(--space-2) 0; padding-inline-start:1.5em; }
.mastery-compare details { margin-top:var(--space-2); }
.mastery-compare summary { cursor:pointer; }
.mastery-compare code { color:var(--text-muted); }
</style>
