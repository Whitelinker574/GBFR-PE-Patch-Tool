import test from 'node:test'
import assert from 'node:assert/strict'
import { compareMasteryNodes } from './runtimeMasteryCompare.js'

test('mastery comparison reports the two independent nodes, not a positional mismatch', () => {
  const live = [{hash:'11111111'}, {hash:'2BE0D486',desc:'DEF +5%'}]
  const catalog = new Map([['8330DD47',{desc:'Skill Cooldown -2%'}]])
  const diff = compareMasteryNodes(live,['0x8330dd47','11111111','887AE0B0'],catalog)
  assert.equal(diff.matched,1)
  assert.deepEqual(diff.liveOnly,[live[1]])
  assert.deepEqual(diff.draftOnly,[{hash:'8330DD47',desc:'Skill Cooldown -2%'}])
  assert.equal(diff.draftCount,2)
})

test('mastery comparison preserves duplicate and unknown draft keys', () => {
  const diff = compareMasteryNodes([{hash:'2BE0D486'}],['2BE0D486','2BE0D486','12345678'])
  assert.equal(diff.matched,1)
  assert.deepEqual(diff.draftOnly.map(n=>n.hash),['2BE0D486','12345678'])
})
