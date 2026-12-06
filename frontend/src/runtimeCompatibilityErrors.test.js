import assert from 'node:assert/strict'
import test from 'node:test'

import { translateRuntimeCompatibilityError } from './runtimeCompatibilityErrors.js'

const unknown = '实时功能仅支持已识别的游戏 2.0.2 / 2.0.3 / 2.0.4 / 2.0.5 可执行文件；当前游戏版本不会连接或写入'

test('runtime compatibility boundaries remain Chinese in Chinese mode', () => {
  assert.equal(translateRuntimeCompatibilityError(unknown, 'zh'), unknown)
})

test('runtime compatibility boundaries are complete and isolated in English mode', () => {
  const translated = translateRuntimeCompatibilityError(`Error: ${unknown}`, 'en')
  assert.doesNotMatch(translated, /[\u3400-\u9fff]/u)
  assert.match(translated, /game 2\.0\.2, 2\.0\.3, 2\.0\.4, 2\.0\.5, 2\.0\.6, and 2\.1\.1/u)
  assert.match(translated, /will not/u)
})

test('stable compatibility codes do not depend on exact Chinese backend copy', () => {
  const unknownCoded = '[GBFR_RUNTIME_UNKNOWN_EXE] 当前版本无法识别'
  assert.match(translateRuntimeCompatibilityError(unknownCoded, 'en'), /game 2\.0\.2, 2\.0\.3, 2\.0\.4, 2\.0\.5, 2\.0\.6, and 2\.1\.1/u)
})

test('an unknown executable points to the official build and keeps offline editing available', () => {
  const error = '[GBFR_RUNTIME_UNKNOWN_EXE] 当前版本无法识别'
  assert.match(translateRuntimeCompatibilityError(error, 'zh'), /2\.0\.2–2\.0\.6 及 2\.1\.1 的 Steam 原版.*离线存档.*先用副本/u)
  assert.match(translateRuntimeCompatibilityError(error, 'en'), /original Steam.*Offline save/u)
})

test('a recognized original 2.1.1 build is distinguished from an unknown executable', () => {
  const error = 'Error: [GBFR_RUNTIME_RECOGNIZED_211] 已识别到 Steam 原版 2.1.1'
  assert.match(translateRuntimeCompatibilityError(error, 'zh'), /Steam 原版 2\.1\.1.*暂未对 2\.1\.1 开放写入.*离线/)
  const english = translateRuntimeCompatibilityError(error, 'en')
  assert.match(translateRuntimeCompatibilityError(error, 'zh'), /只读.*金币.*离线/u)
  assert.match(english, /not enabled for 2\.1\.1.*read-only.*rupies.*Offline/i)
  assert.match(english, /original Steam.*2\.1\.1.*offline/i)
  assert.doesNotMatch(english, /[\u3400-\u9fff]/u)
})
