// Generate the small version-specific bundle from an authorized, local Steam
// extraction. This does not read or modify the game installation.
import { createHash } from 'node:crypto'
import { readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { zstdCompressSync } from 'node:zlib'

const [source, destination] = process.argv.slice(2)
if (!source || !destination) {
  throw new Error('usage: node tools/pack_natural_drop_tables_211.mjs <extracted system/table> <output.zstd.b64>')
}
const tables = [
  ['summon.tbl', 'C177AF925D526E5B7A9CD72B11A80245294A3E8259D6DA09A2C88D5676C48844'],
  ['summon_lot.tbl', '32D9E0AB6ACB011C9C57E4EC5783702F1D2BAED76EFB0F5C35239FB91C7DED88'],
  ['reward_summon_lot.tbl', '23D6B5D6871C70BF3ABA0348D7C2D7D4A2C60D7BE8F7DB83E845E4B18620F2FE'],
  ['reward.tbl', '1C9BC8BDDD89BFCCDCEB0DD7811E7F2A2F79AE4B3E485EE25AEF9699E0D0DD05'],
  ['reward_lot.tbl', '257FE372C1BB8D9AC644676872DD80B1AA5C0DFA5588612386FF404B6C09D1E5'],
  ['endlessmode_package.tbl', '925FDA21220C52B50A39558F121F984C8B0B6EF060047CB755EA7CA24A2AE758'],
]
const raw = Buffer.concat(tables.map(([name, expected]) => {
  const bytes = readFileSync(resolve(source, name))
  const hash = createHash('sha256').update(bytes).digest('hex').toUpperCase()
  if (hash !== expected) throw new Error(`${name}: not the verified Steam 2.1.1 table (${hash})`)
  return bytes
}))
const pack = zstdCompressSync(raw).toString('base64').match(/.{1,96}/g).join('\n') + '\n'
writeFileSync(resolve(destination), pack, { flag: 'wx' })
console.log(`Packed ${tables.length} tables, ${raw.length} bytes uncompressed, ${pack.length} bytes encoded.`)
