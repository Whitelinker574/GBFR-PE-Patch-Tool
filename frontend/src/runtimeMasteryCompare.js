// Compare occurrences, not just a set or array positions. The runtime table
// order is not the preset's order; duplicate draft entries must stay visible.
export function compareMasteryNodes(liveNodes = [], draftHashes = [], catalog = new Map()) {
  const key = value => String(value ?? '').trim().replace(/^0x/i, '').toUpperCase()
  const used = new Map()
  const draft = draftHashes.map(key).filter(h => h && !['00000000', '887AE0B0', 'FFFFFFFF'].includes(h))
  for (const h of draft) used.set(h, (used.get(h) || 0) + 1)
  const liveOnly = []
  let matched = 0
  for (const node of liveNodes) {
    const h = key(node.hash)
    if (used.get(h) > 0) { used.set(h, used.get(h) - 1); matched++ }
    else liveOnly.push(node)
  }
  const draftOnly = []
  for (const h of draft) {
    if (!used.get(h)) continue
    draftOnly.push({ ...(catalog.get(h) || {}), hash: h })
    used.set(h, used.get(h) - 1)
  }
  return { matched, liveOnly, draftOnly, liveCount: liveNodes.length, draftCount: draft.length }
}
