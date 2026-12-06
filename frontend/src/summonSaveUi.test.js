import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const source = readFileSync(new URL('./components/SummonSaveEditor.vue', import.meta.url), 'utf8')

test('new summon labels are preview-only and do not become editable choices', () => {
  assert.match(source, /GetOptions\(\), GetPreviewLabels\(\), FindSaveFiles\(\)/)
  assert.match(source, /previewType\(hash\)\?\.name/)
  assert.match(source, /previewSubParam\(hash\)\?\.name/)
  assert.match(source, /if \(previewOnly\.value\) return/)
  assert.match(source, /v-if="previewOnly"[\s\S]*?不会改写记录[\s\S]*?v-else class="ui-card ui-panel editor"/)
  assert.doesNotMatch(source, /<option v-for="item in options\.preview/)
})
const saveSource = readFileSync(new URL('./components/SaveSourcePicker.vue', import.meta.url), 'utf8')
const shell = readFileSync(new URL('./components/PatchTool.vue', import.meta.url), 'utf8')
const binding = readFileSync(new URL('../wailsjs/go/backend/SummonSaveGen.js', import.meta.url), 'utf8')

test('offline summon editor is separate from the runtime memory page', () => {
  assert.match(shell, /summonSave:\s*\{[\s\S]*?group:\s*'save'/)
  assert.match(shell, /<SummonSaveEditor\s+v-else-if="activeTab === 'summonSave'"/)
  assert.match(shell, /summon:\s*\{[\s\S]*?group:\s*'memory'/)
  assert.doesNotMatch(source, /CharaAcquire|SummonUpdateOwned|process|PID/)
})

test('offline summon writes encodable values by default and keeps natural rules as small hints', () => {
  assert.match(source, /!info\.inventory\.unlocked/)
  assert.match(source, /仍可写入预分配记录/)
  assert.match(source, /天然词池与等级已校验/)
  assert.match(source, /固定词条与等级已校验/)
  assert.match(source, /const mainChoices = computed\(\(\) => options\.traits\)/)
  assert.match(source, /const subChoices = computed\(\(\) => options\.subParams\)/)
  assert.doesNotMatch(source, /:disabled="mode === 'update'"/)
  assert.match(source, /更换种类会以新 SlotID 原子重建该实例/)
  assert.match(source, /已装备的四槽引用会一并迁移/)
  assert.match(source, /原始状态值（字段 1460）/)
  assert.match(source, /不是稀有度；修改已有记录时默认继承原值/)
  assert.match(source, /\.editor \.ui-form-grid \{ align-items:start; \}/)
  assert.match(source, /天然词池、等级与系统开放状态只作提醒/)
  assert.doesNotMatch(source, /forceWrite/)
})

test('generated binding exposes load, create-or-update, and output selection', () => {
  for (const name of ['Apply', 'GetOptions', 'LoadSaveFile', 'SelectInputSave', 'SelectOutputSave']) {
    assert.match(binding, new RegExp(`export function ${name}\\(`))
  }
  assert.match(source, /operation:\s*mode\.value/)
  assert.match(source, /expected:\s*mode\.value === 'update' \? selected\.value : null/)
})

test('2.1.1 copy creation checks the selected source and is distinct from saving edits', () => {
  assert.match(binding, /export function Get211CopyTargets\(/)
  assert.match(binding, /export function Export211TestCopy\(/)
  assert.match(source, /await Get211CopyTargets\(info\.path, selected\.value\)/)
  assert.match(source, /sourcePath: info\.path, exemplar: selected\.value/)
  assert.match(source, /if \(!confirmed \|\| token !== copyToken \|\| !canCheckCopy\.value\) return/)
  assert.match(source, /<details[^>]*class="[^"]*copy-panel"/)
  assert.match(source, /已支持文件回读，尚未验证游戏载入/)
  assert.match(source, /<code>\{\{ copy\.result\.path \}\}<\/code>/)
  assert.match(source, /bonusTableValue\(copy\.bonusHash, tier\)/)
  assert.match(source, /if \(!Number\.isFinite\(value\)\) return ''/)
  assert.doesNotMatch(source, /inputPath\.value\s*=\s*(?:copy\.)?result\.path/)
})

test('offline summon editor uses the shared save source and writes only to the selected save', () => {
  assert.match(source, /import SaveSourcePicker from '\.\/SaveSourcePicker\.vue'/)
  assert.match(source, /<SaveSourcePicker[\s\S]*?:slots="saveSlots"[\s\S]*?@select="load"[\s\S]*?@browse="browseInput"/)
  assert.match(saveSource, /选择存档槽/)
  assert.match(saveSource, /saveSlotLabel/)
  assert.match(saveSource, /`存档 \$\{match\[1\]\}`/)
  assert.match(saveSource, /selected-save/)
  assert.match(saveSource, /repeat\(auto-fit,minmax\(118px,1fr\)\)/)
  assert.doesNotMatch(saveSource, />刷新</)
  assert.doesNotMatch(source, /另存为新存档|SelectOutputSave|const outputPath|v-model="outputPath"|output-mode|mode-choice/)
  assert.match(source, /保存到当前存档/)
  assert.match(source, /自动备份.*回读验证/)
  assert.match(source, /Apply\([\s\S]*?inputPath\.value\.trim\(\)\)/)
  assert.doesNotMatch(source, /class="path-grid"/)
  assert.doesNotMatch(source, /<span class="ui-field-label">输入存档<\/span>/)
})
