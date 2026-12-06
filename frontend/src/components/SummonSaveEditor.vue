<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { FindSaveFiles, GetLastSavePath, SetLastSavePath } from '../../wailsjs/go/backend/App'
import { Apply, Export211TestCopy, Get211CopyTargets, GetOptions, GetPreviewLabels, LoadSaveFile, SelectInputSave } from '../../wailsjs/go/backend/SummonSaveGen'
import { summonAssetIcon, traitAssetIcon } from '../gameAssetIcons'
import { language } from '../i18n'
import ConfirmDialog from './ConfirmDialog.vue'
import SaveSourcePicker from './SaveSourcePicker.vue'

const emit = defineEmits(['status'])
const confirmDialog = ref(null)
const loading = ref(false)
const writing = ref(false)
const inputPath = ref('')
const saveSlots = ref([])
const info = reactive({ path: '', inventory: { unlocked: false, capacity: 0, occupied: 0, maxSlotId: 0, records: [] } })
const options = reactive({ types: [], traits: [], subParams: [], previewTypes: [], previewSubParams: [] })
const mode = ref('update')
const filter = ref('')
const selectedUnitID = ref(-1)
const form = reactive({ typeHash: 0, mainTraitHash: 0, subParamHash: 0, mainTraitLevel: 1, subParamLevel: 0, rank: 2 })
const copy = reactive({ checked: false, targets: [], typeHash: 0, bonusHash: 0, tier: 0, result: null, error: '' })
const copyBusy = ref(false)
const copyBonuses = computed(() => options.previewSubParams)
let copyToken = 0

function hex(value) { return `0x${(Number(value || 0) >>> 0).toString(16).toUpperCase().padStart(8, '0')}` }
const tx = (zh, en) => language.value === 'en' ? en : zh
function previewType(hash) { return options.previewTypes.find(item => (item.hash >>> 0) === (hash >>> 0)) }
function previewSubParam(hash) { return options.previewSubParams.find(item => (item.hash >>> 0) === (hash >>> 0)) }
function typeName(hash) { return options.types.find(item => (item.hash >>> 0) === (hash >>> 0))?.name || previewType(hash)?.name || hex(hash) }
function traitName(hash) { return options.traits.find(item => (item.hash >>> 0) === (hash >>> 0))?.name || hex(hash) }
function subName(hash) { return options.subParams.find(item => (item.hash >>> 0) === (hash >>> 0))?.name || previewSubParam(hash)?.name || hex(hash) }
function typeIcon(hash) { return summonAssetIcon({ typeHash: hash, iconTypeHash: previewType(hash)?.iconTypeHash }) }
function mainIcon(hash) { return traitAssetIcon({ hash, name: traitName(hash) }) }
function optionLabel(item) { return `${item.name} · ${hex(item.hash)}` }
function bonusTableValue(hash, tier) {
  const bonus = previewSubParam(hash)
  const value = bonus?.values?.[tier]
  if (!Number.isFinite(value)) return ''
  return `+${value}${bonus.unit === 'pct' ? '%' : ''}`
}

const rulesByType = computed(() => new Map((options.rules || []).map(rule => [Number.parseInt(rule.typeHash, 16) >>> 0, rule])))
const currentRule = computed(() => rulesByType.value.get(Number(form.typeHash) >>> 0) || null)
const allowedMainHashes = computed(() => new Set((currentRule.value?.mainTraitHashes || []).map(value => Number.parseInt(value, 16) >>> 0)))
const allowedSubHashes = computed(() => new Set((currentRule.value?.subParamHashes || []).map(value => Number.parseInt(value, 16) >>> 0)))
const mainChoices = computed(() => options.traits)
const subChoices = computed(() => options.subParams)
const naturalMainLevels = computed(() => currentRule.value?.mainTraitLevels || [])
const naturalSubLevels = computed(() => currentRule.value?.subParamLevels || [])
const fixedRule = computed(() => currentRule.value?.mode === '固定')
const currentFieldsUnchanged = computed(() => !!selected.value &&
  (form.typeHash >>> 0) === (selected.value.state.typeHash >>> 0) &&
  (form.mainTraitHash >>> 0) === (selected.value.state.mainTraitHash >>> 0) && Number(form.mainTraitLevel) === Number(selected.value.state.mainTraitLevel) &&
  (form.subParamHash >>> 0) === (selected.value.state.subParamHash >>> 0) && Number(form.subParamLevel) === Number(selected.value.state.subParamLevel))

const records = computed(() => Array.isArray(info.inventory?.records) ? info.inventory.records : [])
const selected = computed(() => records.value.find(item => Number(item.unitId) === Number(selectedUnitID.value)) || null)
const previewOnly = computed(() => mode.value === 'update' && !!selected.value &&
  Boolean(previewType(selected.value.state.typeHash) || previewSubParam(selected.value.state.subParamHash)))
const canCheckCopy = computed(() => mode.value === 'update' && !!selected.value && !previewOnly.value &&
  info.inventory.unlocked && inputPath.value.trim() === info.path && !loading.value && !writing.value && !copyBusy.value)
const filteredRecords = computed(() => {
  const query = filter.value.trim().toLowerCase()
  if (!query) return records.value
  return records.value.filter(item => `${typeName(item.state.typeHash)} ${hex(item.state.typeHash)} ${item.slotId}`.toLowerCase().includes(query))
})
const subOption = computed(() => options.subParams.find(item => (item.hash >>> 0) === (form.subParamHash >>> 0)))
const validation = computed(() => {
  if (mode.value === 'update' && !selected.value) return '请选择一颗已有召唤石。'
  if (previewOnly.value) return tx('2.1.1 新记录仅用于预览，原记录不会变更。', 'New 2.1.1 records can be viewed only; the original record is unchanged.')
  if (!options.types.some(item => (item.hash >>> 0) === (form.typeHash >>> 0))) return '召唤石种类不在已审计目录。'
  if (!options.traits.some(item => (item.hash >>> 0) === (form.mainTraitHash >>> 0))) return '主加护不在已审计目录。'
  if (!options.subParams.some(item => (item.hash >>> 0) === (form.subParamHash >>> 0))) return '副词条不在已审计目录。'
  if (!Number.isInteger(Number(form.mainTraitLevel)) || Number(form.mainTraitLevel) < 0 || Number(form.mainTraitLevel) > 0xFFFFFFFF) return '主加护等级无法编码为 uint32。'
  if (!Number.isInteger(Number(form.subParamLevel)) || Number(form.subParamLevel) < 0 || Number(form.subParamLevel) > 0xFFFFFFFF) return '副词条等级无法编码为 uint32。'
  if (!Number.isInteger(Number(form.rank)) || Number(form.rank) < 0 || Number(form.rank) > 0xFFFFFFFF) return '原始状态值（字段 1460）无法编码为 uint32。'
  if (!inputPath.value.trim()) return '请选择存档。'
  return ''
})

function syncForm(state) {
  if (state) { Object.assign(form, state); return }
  const rule = (options.rules || []).find(item => item.mode === '随机' && item.mainTraitHashes?.length && item.subParamHashes?.length)
  Object.assign(form, {
    typeHash: rule ? Number.parseInt(rule.typeHash, 16) >>> 0 : options.types[0]?.hash || 0,
    mainTraitHash: rule ? Number.parseInt(rule.mainTraitHashes[0], 16) >>> 0 : options.traits[0]?.hash || 0,
    subParamHash: rule ? Number.parseInt(rule.subParamHashes[0], 16) >>> 0 : options.subParams[0]?.hash || 0,
    mainTraitLevel: Number(rule?.mainTraitLevels?.[0] || 1), subParamLevel: Number(rule?.subParamLevels?.[0] || 0), rank: 2,
  })
}

function onTypeChanged() {
  const rule = currentRule.value
  if (!rule) return
  form.mainTraitHash = Number.parseInt(rule.mainTraitHashes?.[0] || '0', 16) >>> 0
  form.subParamHash = Number.parseInt(rule.subParamHashes?.[0] || '0', 16) >>> 0
  form.mainTraitLevel = Number(rule.mainTraitLevels?.[0] ?? 0)
  form.subParamLevel = Number(rule.subParamLevels?.[0] ?? 0)
}

function selectRecord(record) {
  if (!record) return
  resetCopy()
  mode.value = 'update'
  selectedUnitID.value = Number(record.unitId)
  syncForm(record.state)
}

function beginCreate() {
  resetCopy()
  mode.value = 'create'
  selectedUnitID.value = -1
  syncForm(null)
}

function applyInfo(next) {
  Object.assign(info, next || {})
  if (mode.value === 'update') {
    const record = records.value.find(item => Number(item.unitId) === Number(selectedUnitID.value)) || records.value[0]
    if (record) selectRecord(record)
    else beginCreate()
  }
}

async function load(path = inputPath.value) {
  if (!String(path || '').trim()) return
  resetCopy()
  loading.value = true
  try {
    const next = await LoadSaveFile(String(path).trim())
    inputPath.value = next.path
    applyInfo(next)
    await SetLastSavePath(next.path)
    emit('status', next.inventory.unlocked
      ? `已加载召唤石存档：${next.inventory.occupied}/${next.inventory.capacity}`
      : '已加载存档，但召唤系统尚未由游戏开放；仍可写入预分配记录，但不保证游戏开放该系统。', next.inventory.unlocked ? 'success' : 'warning')
  } catch (error) {
    emit('status', String(error), 'error')
  } finally { loading.value = false }
}

async function browseInput() {
  try { const path = await SelectInputSave(); if (path) await load(path) } catch (error) { emit('status', String(error), 'error') }
}
async function write() {
  if (validation.value || writing.value) { if (validation.value) emit('status', validation.value, 'error'); return }
  const operationLabel = mode.value === 'create' ? '新增召唤石' : `修改 SlotID ${selected.value.slotId}`
  const confirmed = await confirmDialog.value?.ask({
    title: operationLabel,
    message: '将自动备份并保存到当前存档，写入后重新打开验证。',
    detail: mode.value === 'create'
      ? '种类、主加护、副词条、等级和原始状态字段会作为一条新记录写入；天然规则只作提醒，写后逐字段回读。'
      : (form.typeHash >>> 0) === (selected.value.state.typeHash >>> 0)
        ? '保持原召唤石种类，写入主加护、副词条、等级和原始状态字段；写后逐字段回读。'
        : '更换种类会以新 SlotID 原子重建该实例，并同步替换已装备引用；写后重新打开存档逐字段验证。',
    confirmLabel: '确认写入', tone: 'warning',
  })
  if (!confirmed) return
  writing.value = true
  try {
    const draft = {
      typeHash: Number(form.typeHash) >>> 0,
      mainTraitHash: Number(form.mainTraitHash) >>> 0,
      subParamHash: Number(form.subParamHash) >>> 0,
      mainTraitLevel: Number(form.mainTraitLevel),
      subParamLevel: Number(form.subParamLevel),
      rank: Number(form.rank),
    }
    const result = await Apply({ operation: mode.value, expected: mode.value === 'update' ? selected.value : null, draft }, inputPath.value.trim())
    inputPath.value = result.outputPath
    applyInfo({ path: result.outputPath, inventory: result.inventory })
    selectRecord(result.record)
    emit('status', `${operationLabel}完成，已回读验证${result.backupPath ? `；备份：${result.backupPath}` : ''}`, 'success')
  } catch (error) {
    emit('status', String(error), 'error')
  } finally { writing.value = false }
}

function resetCopy() {
  copyToken++
  Object.assign(copy, { checked: false, targets: [], typeHash: 0, bonusHash: 0, tier: 0, result: null, error: '' })
}

async function checkCopyTargets() {
  if (!canCheckCopy.value) return
  resetCopy()
  const token = copyToken
  copyBusy.value = true
  try {
    const targets = await Get211CopyTargets(info.path, selected.value)
    if (token !== copyToken) return
    copy.targets = targets || []
    copy.typeHash = copy.targets[0]?.hash || 0
    copy.bonusHash = copyBonuses.value[0]?.hash || 0
    copy.checked = true
  } catch (error) {
    if (token === copyToken) copy.error = tx(String(error), 'Could not verify this summon as a template for a 2.1.1 copy.')
  } finally { copyBusy.value = false }
}

async function exportCopy() {
  if (!canCheckCopy.value || !copy.typeHash || !copy.bonusHash) return
  const token = copyToken
  const request = {
    sourcePath: info.path, exemplar: selected.value, newTypeHash: copy.typeHash,
    subParamHash: copy.bonusHash, subParamTier: copy.tier,
  }
  const confirmed = await confirmDialog.value?.ask({
    title: tx('生成 2.1.1 测试副本', 'Create a 2.1.1 test copy'),
    message: tx('只在独立副本里加一颗，不覆盖源存档，也不改变已装备的召唤石。', 'Adds one summon to a separate copy. The source save and equipped summons are unchanged.'),
    detail: tx('工具会重新打开副本回读；尚未验证游戏读取生成实例的结果。', 'The tool verifies the file by reopening it. In-game loading has not been verified.'),
    confirmLabel: tx('生成副本', 'Create copy'), tone: 'warning',
  })
  if (!confirmed || token !== copyToken || !canCheckCopy.value) return
  copyBusy.value = true
  copy.error = ''
  copy.result = null
  try {
    const result = await Export211TestCopy(request)
    if (token === copyToken) copy.result = result
    emit('status', tx(`测试副本已写入并回读：${result.path}`, `Test copy written and read back: ${result.path}`), 'success')
  } catch (error) {
    if (token === copyToken) copy.error = tx(String(error), 'Could not create and verify the test copy. The source save was not changed.')
  } finally { copyBusy.value = false }
}

onMounted(async () => {
  loading.value = true
  try {
    const [catalog, preview, slots, lastPath] = await Promise.all([GetOptions(), GetPreviewLabels(), FindSaveFiles(), GetLastSavePath()])
    Object.assign(options, catalog || {}, { previewTypes: preview?.types || [], previewSubParams: preview?.subParams || [] })
    saveSlots.value = Array.isArray(slots) ? slots : []
    syncForm(null)
    if (lastPath) await load(lastPath)
  } catch (error) { emit('status', String(error), 'error') }
  finally { loading.value = false }
})
</script>

<template>
  <div class="summon-save-page ui-page is-wide ui-page-stack">
    <ConfirmDialog ref="confirmDialog" />
    <SaveSourcePicker v-model="inputPath" :slots="saveSlots" :busy="loading" :loaded="!!info.path" :summary="info.path ? `${info.inventory.occupied} / ${info.inventory.capacity} 条` : ''" @select="load" @browse="browseInput" />

    <section v-if="info.path" class="system-card ui-card ui-panel is-compact">
      <div class="ui-split">
        <div><h2 class="ui-section-title">召唤石存档结构</h2><p class="ui-section-copy">复用存档预分配的 1000 条记录；写入记录不等于替游戏解锁 DLC 系统。</p></div>
        <span class="ui-tag" :class="info.inventory?.unlocked ? 'is-success' : 'is-warning'">{{ info.inventory?.unlocked ? '系统已开放' : '系统未开放' }}</span>
      </div>
      <p v-if="info.path && !info.inventory.unlocked" class="locked-note">检测到召唤系统尚未开放；仍可写入预分配记录，但不承诺替游戏解锁 DLC 系统。</p>
      <small class="ui-hint">天然词池、等级与系统开放状态只作提醒；所选可编码值不会被拦截。</small>
    </section>

    <details v-if="info.path && info.inventory.unlocked" class="ui-card ui-panel is-compact copy-panel">
      <summary class="ui-section-title">{{ tx('生成新版召唤石测试副本', 'Create a test copy with a new summon') }} <span class="ui-tag is-warning">{{ tx('2.1.1 · 实验', '2.1.1 · Experimental') }}</span></summary>
      <p class="ui-section-copy">{{ tx('从下方背包选一颗旧款同系召唤石，保留它的主加护与等级，只往独立副本加入一颗新版召唤石。源存档和装备不变。', 'Pick an existing summon below. The new summon keeps its main trait and level and is added to a separate copy without changing equipped summons or the source save.') }}</p>
      <div class="ui-split">
        <span>{{ selected && mode === 'update' ? `${typeName(selected.state.typeHash)} · #${selected.slotId}` : tx('尚未选择背包中的召唤石', 'No inventory summon selected') }}</span>
        <button class="ui-btn is-sm" :disabled="!canCheckCopy" @click="checkCopyTargets">{{ copyBusy ? tx('处理中…', 'Working…') : tx('核对可用的同系类型', 'Check compatible types') }}</button>
      </div>
      <p v-if="copy.checked && !copy.targets.length" class="ui-hint">{{ tx('没有同系的 2.1.1 类型。请选择另一颗背包召唤石。', 'No matching 2.1.1 type. Choose another summon from the inventory.') }}</p>
      <template v-if="copy.targets.length">
        <div class="ui-form-grid">
          <label class="ui-field"><span class="ui-field-label">{{ tx('加入新版类型', 'New type') }}</span><select v-model.number="copy.typeHash" class="ui-select" :disabled="copyBusy"><option v-for="item in copy.targets" :key="item.hash" :value="item.hash">{{ item.name }}</option></select></label>
          <label class="ui-field"><span class="ui-field-label">{{ tx('装备加成', 'Equipment bonus') }}</span><select v-model.number="copy.bonusHash" class="ui-select" :disabled="copyBusy"><option v-for="item in copyBonuses" :key="item.hash" :value="item.hash">{{ item.name }}</option></select></label>
          <label class="ui-field"><span class="ui-field-label">{{ tx('加成档位 · 原表数值', 'Bonus tier · table value') }}</span><select v-model.number="copy.tier" class="ui-select" :disabled="copyBusy"><option v-for="tier in [0, 1, 2]" :key="tier" :value="tier">{{ tier + 1 }} · {{ bonusTableValue(copy.bonusHash, tier) }}</option></select></label>
        </div>
        <div class="ui-split">
          <p class="ui-hint">{{ tx('副本保存到临时目录。已支持文件回读，尚未验证游戏载入。', 'The copy goes to a temporary folder. File readback is supported; in-game loading has not been verified.') }}</p>
          <button class="ui-btn is-primary" :disabled="!canCheckCopy || !copy.bonusHash" @click="exportCopy">{{ tx('生成独立副本', 'Create separate copy') }}</button>
        </div>
      </template>
      <p v-if="copy.error" class="validation-error" role="alert">{{ copy.error }}</p>
      <p v-if="copy.result" class="copy-result" role="status">{{ tx('已回读验证。副本路径：', 'Readback verified. Copy path:') }} <code>{{ copy.result.path }}</code></p>
    </details>

    <section v-if="info.path" class="workspace ui-card-grid">
      <aside class="ui-card ui-panel is-compact">
        <div class="ui-split"><h3 class="ui-section-title">已有召唤石</h3><button class="ui-btn is-primary is-sm" @click="beginCreate">＋ 新增</button></div>
        <input v-model="filter" class="ui-input" placeholder="名称、Hash 或 SlotID" />
        <div class="record-list ui-list ui-scroll-region">
          <button v-for="record in filteredRecords" :key="record.unitId" class="record-row ui-row" :class="{ 'is-on': selectedUnitID === record.unitId && mode === 'update' }" @click="selectRecord(record)">
            <img v-if="typeIcon(record.state.typeHash)" :src="typeIcon(record.state.typeHash)" alt="" />
            <span class="slot">#{{ record.slotId }}</span><span class="ui-truncate">{{ typeName(record.state.typeHash) }}</span><span class="ui-tag" title="独立存档字段 1460，不是召唤石稀有度">状态 {{ record.state.rank }}</span>
          </button>
        </div>
      </aside>

      <section v-if="previewOnly" class="ui-card ui-panel editor">
        <div class="ui-split"><h3 class="ui-section-title">{{ typeName(selected.state.typeHash) }} · #{{ selected.slotId }}</h3><span class="ui-tag is-warning">{{ tx('仅预览', 'Preview only') }}</span></div>
        <p class="ui-section-copy">{{ tx('名称与可识别档位的数值来自 2.1.1 原表，仅供查看，不是实战面板，也不会改写记录。', 'Names and recognized tier values come from the 2.1.1 tables. This is a preview, not a combat stat calculation, and does not modify the record.') }}</p>
        <div class="ui-form-grid">
          <div class="ui-field"><span class="ui-field-label">{{ tx('主加护', 'Main trait') }}</span><span>{{ traitName(selected.state.mainTraitHash) }} · Lv{{ selected.state.mainTraitLevel }}</span></div>
          <div class="ui-field"><span class="ui-field-label">{{ tx('装备加成与原始档位', 'Equipment bonus and raw tier') }}</span><span>{{ subName(selected.state.subParamHash) }} · {{ selected.state.subParamLevel }}</span><small v-if="previewType(selected.state.typeHash) && bonusTableValue(selected.state.subParamHash, selected.state.subParamLevel)">{{ tx('原表数值', 'Table value') }}：{{ bonusTableValue(selected.state.subParamHash, selected.state.subParamLevel) }}</small></div>
          <div class="ui-field"><span class="ui-field-label">{{ tx('种类哈希', 'Type hash') }}</span><code>{{ hex(selected.state.typeHash) }}</code></div>
        </div>
      </section>
      <section v-else class="ui-card ui-panel editor">
        <div class="ui-split"><div><small>{{ mode === 'create' ? 'CREATE' : `UNIT ${selected?.unitId}` }}</small><h3 class="ui-section-title">{{ mode === 'create' ? '新增一颗召唤石' : `修改 SlotID ${selected?.slotId || '—'}` }}</h3></div><span class="ui-tag is-success">{{ fixedRule ? '固定词条与等级已校验' : '天然词池与等级已校验' }}</span></div>
        <div class="ui-form-grid">
          <label class="ui-field wide"><span class="ui-field-label">召唤石种类</span><select v-model.number="form.typeHash" class="ui-select" @change="onTypeChanged"><option v-for="item in options.types" :key="item.hash" :value="item.hash">{{ optionLabel(item) }} · {{ item.tier }} · 消耗{{ item.equipCost }} · {{ item.mode }}</option></select><small v-if="mode === 'update' && selected && (form.typeHash >>> 0) !== (selected.state.typeHash >>> 0)">换种类时会生成新的物品 SlotID，已装备的四槽引用会一并迁移。</small></label>
          <label class="ui-field wide"><span class="ui-field-label">主加护</span><span class="select-with-icon"><img v-if="mainIcon(form.mainTraitHash)" :src="mainIcon(form.mainTraitHash)" alt="" /><select v-model.number="form.mainTraitHash" class="ui-select"><option v-for="item in mainChoices" :key="item.hash" :value="item.hash">{{ optionLabel(item) }}</option></select></span></label>
          <label class="ui-field"><span class="ui-field-label">主加护等级</span><input v-model.number="form.mainTraitLevel" class="ui-input" type="number" min="0" max="4294967295" /></label>
          <label class="ui-field wide"><span class="ui-field-label">副词条</span><select v-model.number="form.subParamHash" class="ui-select"><option v-for="item in subChoices" :key="item.hash" :value="item.hash">{{ optionLabel(item) }}</option></select><small>{{ subName(form.subParamHash) }}</small></label>
          <label class="ui-field"><span class="ui-field-label">副词条档位</span><input v-model.number="form.subParamLevel" class="ui-input" type="number" min="0" max="4294967295" /><small v-if="subOption?.values?.[Number(form.subParamLevel)] !== undefined">当前表值：+{{ subOption.values[Number(form.subParamLevel)] }}{{ subOption.isPercent ? '%' : '' }}</small></label>
          <label class="ui-field"><span class="ui-field-label">原始状态值（字段 1460）</span><input v-model.number="form.rank" class="ui-input" type="number" min="0" max="4294967295" /><small>不是稀有度；修改已有记录时默认继承原值，当前实存档常见值为 2。</small></label>
        </div>
        <div class="write-panel">
          <div class="ui-section-title"><span>保存到当前存档</span><small>自动备份，写入后回读验证</small></div>
        </div>
        <div class="write-row"><p :class="validation ? 'validation-error' : 'validation-ok'">{{ validation || '可编码字段检查通过；写后会重新打开存档逐字段验证。' }}</p><button class="ui-btn is-primary" :disabled="!!validation || writing" @click="write">{{ writing ? '写入并验证中…' : mode === 'create' ? '新增到存档' : '保存修改' }}</button></div>
      </section>
    </section>
    <div v-else-if="!loading" class="ui-empty">先从上方选择一个游戏存档槽，或浏览其他存档文件。</div>
  </div>
</template>

<style scoped>
.summon-save-page { padding-bottom:var(--space-8); }
.system-card { display:grid; gap:var(--space-3); }
.copy-panel summary { cursor:pointer; }
.copy-panel[open] > :not(summary) { margin-top:var(--space-3); }
.copy-panel .ui-split { flex-wrap:wrap; }
.copy-result { overflow-wrap:anywhere; color:var(--success); }
.locked-note { margin:0; padding:var(--space-3); border-left:3px solid var(--warning); background:var(--surface-sunken); color:var(--text-secondary); }
.workspace { --ui-grid-min:360px; grid-template-columns:minmax(300px,.85fr) minmax(0,1.3fr); }
.record-list { max-height:min(62vh,600px); }
.record-row { width:100%; grid-template-columns:40px 48px minmax(0,1fr) auto; text-align:left; cursor:pointer; }
.record-row img,.select-with-icon img { width:36px; height:36px; object-fit:contain; border:1px solid var(--line-soft); border-radius:7px; background:var(--surface-field); }
.slot,small { font-family:var(--font-data); color:var(--text-muted); }
.editor { align-content:start; }
.editor .ui-form-grid { align-items:start; }
.editor .wide { grid-column:1 / -1; }
.select-with-icon { display:flex; align-items:center; gap:var(--space-3); }
.select-with-icon .ui-select { min-width:0; flex:1; }
.write-panel { display:grid; gap:var(--space-3); padding-top:var(--space-4); border-top:1px solid var(--line-soft); }
.write-panel .ui-section-title { display:flex; align-items:baseline; justify-content:space-between; gap:var(--space-3); }
.write-panel .ui-section-title small { color:var(--text-muted); font-size:var(--fs-xs); font-weight:var(--weight-regular); }
.write-row { display:flex; align-items:center; justify-content:space-between; gap:var(--space-4); }
.write-row p { margin:0; }
.validation-error { color:var(--danger); }.validation-ok { color:var(--success); }
@container ui-page (max-width:800px) { .workspace { grid-template-columns:minmax(0,1fr); }.record-list { max-height:280px; } }
@container ui-page (max-width:520px) { .write-row { align-items:stretch; flex-direction:column; }.write-row .ui-btn { width:100%; } }
</style>
