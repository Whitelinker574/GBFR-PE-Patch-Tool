<script setup>
import { computed, onBeforeUnmount, onDeactivated, ref, watch } from 'vue'
import { SummonReadInventory211, SummonGetOptions } from '../../wailsjs/go/backend/App'
import { GetPreviewLabels } from '../../wailsjs/go/backend/SummonSaveGen'
import { language } from '../i18n'

const tx = (zh, en) => language.value === 'en' ? en : zh
const rows = ref(null), busy = ref(false), error = ref(''), search = ref(''), page = ref(0)
const pageSize = 24
let epoch = 0
function reset() {epoch++; rows.value = null; busy.value = false; error.value = ''; page.value = 0}
onBeforeUnmount(reset)
onDeactivated(reset)
watch(language, reset, { flush: 'sync' })
watch(search, () => { page.value = 0 })
const hex = n => (n >>> 0).toString(16).toUpperCase().padStart(8, '0')
async function refresh() {
  if (busy.value) return
  reset()
  const ticket = epoch
  busy.value = true
  try {
    const [snap, old, extra] = await Promise.all([SummonReadInventory211(), SummonGetOptions(), GetPreviewLabels()])
    if (ticket !== epoch) return
    if (snap?.stableReads !== 3 || snap?.gameVersion !== '2.1.1' || !Array.isArray(snap.records)) throw new Error(tx('背包读取不完整', 'Incomplete inventory read'))
    const names = items => new Map(items.map(i => [i.hash >>> 0, i.name]))
    const type = names([...(old.types || []), ...(extra.types || [])])
    const main = names(old.traits || [])
    const sub = names([...(old.subParams || []), ...(extra.subParams || [])])
    rows.value = snap.records.map(r => {
      const s = r.state
      const name = type.get(s.typeHash >>> 0) || hex(s.typeHash), trait = main.get(s.mainTraitHash >>> 0) || hex(s.mainTraitHash), bonus = sub.get(s.subParamHash >>> 0) || hex(s.subParamHash)
      return { slot: r.slotId, name, trait, bonus, state: s, searchable: [r.slotId,name,trait,bonus,hex(s.typeHash),hex(s.mainTraitHash),hex(s.subParamHash)].join(' ').toLowerCase() }
    }).sort((a, b) => a.slot - b.slot)
  } catch (e) {
    if (ticket === epoch) error.value = String(e)
  } finally { if (ticket === epoch) busy.value = false }
}
const filtered = computed(() => (rows.value || []).filter(row => row.searchable.includes(search.value.trim().toLowerCase())))
const visible = computed(() => filtered.value.slice(page.value * pageSize,(page.value + 1) * pageSize))
</script>

<template>
  <section class="ui-card ui-panel is-compact summon-bag-read">
    <div class="ui-split">
      <div><strong>{{ tx('游戏中的召唤石背包', 'In-game summon inventory') }}</strong><p class="ui-section-copy">{{ tx('读取已载入角色的整个背包，不必先选中召唤石；此处只查看，不写入。', 'Read the loaded save’s full inventory without selecting a stone. This view does not write to the game.') }}</p></div>
      <button class="ui-btn is-sm" type="button" @click="refresh" :disabled="busy">{{ busy ? tx('正在读取…', 'Reading…') : tx('读取召唤石背包', 'Read summon inventory') }}</button>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <template v-if="rows">
      <div class="ui-split"><span role="status">{{ tx(`3 次稳定读取 · 已持有 ${rows.length} 颗`, `3 stable reads · ${rows.length} owned`) }}</span>
        <input v-model="search" class="ui-input" :placeholder="tx('名称、词条、哈希或槽位', 'Name, trait, hash or slot')" :aria-label="tx('筛选召唤石', 'Filter summons')" /></div>
      <ol v-if="visible.length" class="bag-rows"><li v-for="row in visible" :key="row.slot"><b>#{{ row.slot }} · {{ row.name }}</b>
        <span>{{ row.trait }} · Lv{{ row.state.mainTraitLevel }}</span><span>{{ row.bonus }} · {{ tx('档位', 'tier') }} {{ row.state.subParamLevel }}</span><small>{{ tx('原始状态', 'Raw state') }} {{ row.state.rank }}</small>
      </li></ol>
      <p v-else>{{ tx('没有匹配的召唤石。', 'No matching summons.') }}</p>
      <div v-if="filtered.length > pageSize" class="ui-split"><button type="button" class="ui-btn is-sm" :disabled="!page" @click="page--">{{ tx('上一页', 'Previous') }}</button>
        <span>{{ page + 1 }} / {{ Math.ceil(filtered.length / pageSize) }}</span>
        <button type="button" class="ui-btn is-sm" :disabled="(page + 1) * pageSize >= filtered.length" @click="page++">{{ tx('下一页', 'Next') }}</button></div>
    </template>
  </section>
</template>

<style scoped>
.summon-bag-read .ui-split {flex-wrap:wrap;gap:var(--space-2)}
.summon-bag-read input {width:min(100%,22rem)}
.bag-rows {list-style:none;margin:var(--space-2) 0;padding:0;max-height:22rem;overflow:auto}
.bag-rows li {display:flex;gap:var(--space-3);flex-wrap:wrap;align-items:baseline;border-bottom:1px solid var(--line-soft);padding:var(--space-2) 0}
.bag-rows small {color:var(--text-muted)}
</style>
