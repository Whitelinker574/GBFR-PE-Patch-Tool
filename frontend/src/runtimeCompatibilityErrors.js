const compatibilityCode = /^\[(GBFR_RUNTIME_UNKNOWN_EXE|GBFR_RUNTIME_RECOGNIZED_211)\]\s*/u
const legacyUnknownBuildBoundary = /^(.*?)仅支持已识别的游戏 2\.0\.2 \/ 2\.0\.3(?: \/ 2\.0\.4)?(?: \/ 2\.0\.5)?(?: \/ 2\.0\.6)? 可执行文件；当前游戏版本不会连接或写入$/u

function featureLabel(value) {
  const source = String(value || '').trim()
  if (!source || source === '实时功能') return 'Live features'
  return 'This live feature'
}

export function translateRuntimeCompatibilityError(value, locale = 'zh') {
  const source = String(value ?? '').replace(/^Error:\s*/iu, '')
  const coded = source.match(compatibilityCode)
  const display = source.replace(compatibilityCode, '')
  if (coded?.[1] === 'GBFR_RUNTIME_RECOGNIZED_211') {
    return locale === 'en'
      ? 'Detected the original Steam game 2.1.1. This operation is not connected and did not modify the game. Use the dedicated read-only controls for party loadouts, the character panel, mastery, summon inventory or rupies and MSP. Offline save tools remain available.'
      : '已识别到 Steam 原版 2.1.1。此操作未连接，未修改游戏。只读功能有独立入口：队伍配装、角色面板与专精、召唤石背包、金币与 MSP。离线存档工具也可继续使用。'
  }
  if (locale !== 'en') {
    return coded
      ? '未识别到已验证的游戏 EXE，实时功能未连接，也没有写入游戏。此编辑入口支持 2.0.2–2.0.6 的 Steam 原版；2.1.1 的只读入口独立核验。可单独打开离线存档工具；新版存档请先用副本核对。'
      : display
  }

  const match = display.match(legacyUnknownBuildBoundary)
  if (coded?.[1] === 'GBFR_RUNTIME_UNKNOWN_EXE' || match) {
    return `${featureLabel(match?.[1])} supports original Steam game 2.0.2, 2.0.3, 2.0.4, 2.0.5, and 2.0.6 executables. This unknown game build will not be connected to or modified. The separate 2.1.1 read-only controls require an original Steam build. Offline save tools are still available; check newer saves on a copy first.`
  }
  return display
}
