import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'

const vue = readFileSync(new URL('./components/LoadoutEditor.vue', import.meta.url), 'utf8')
const handlers = ['readRuntimePanel', 'pauseRuntimePanelLive'].map(name =>
  vue.match(new RegExp(`(?:async )?function ${name}\\([^)]*\\) \\{[\\s\\S]*?\\n\\}`))[0]).join('\n')

test('the user can stop live following even while the current read is pending', () => {
  assert.match(vue, /:disabled="runtimePanelLoading && !runtimePanelLive" @click="toggleRuntimePanelLive"/)
})

test('a late game panel cannot replace another character or clear a newer read', async () => {
  for (const fail of [false, true]) {
    const jobs = []
    const v = value => ({ value })
    const vm = { props: { charaHash: 'A' }, runtimePanelStats: v(null), runtimePanelLoading: v(false),
      statPanelMode: v('estimate'), runtimePanelError: v(''), clearInterval,
      LoadoutRuntimePanelStats: () => new Promise((resolve, reject) => jobs.push({ resolve, reject })) }
    const api = runInNewContext(`let runtimePanelTimer=0, runtimePanelEpoch=0; ${handlers}\n;({ readRuntimePanel,pauseRuntimePanelLive })`, vm)
    const old = api.readRuntimePanel()
    vm.props.charaHash = 'B'
    api.pauseRuntimePanelLive()
    const next = api.readRuntimePanel()
    if (fail) jobs[0].reject('old error')
    else jobs[0].resolve({ characterHash: 'A' })
    await old
    assert.equal(vm.runtimePanelStats.value, null)
    assert.equal(vm.runtimePanelError.value, '')
    assert.equal(vm.runtimePanelLoading.value, true)
    jobs[1].resolve({ characterHash: 'B' })
    await next
    assert.equal(vm.runtimePanelStats.value.characterHash, 'B')
    assert.equal(vm.runtimePanelLoading.value, false)
  }
})
