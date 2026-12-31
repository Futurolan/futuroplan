import { readdirSync, readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { brandOf, brands, logoOf } from './brands'

test.each([
  ['Arista', 'arista'], ['ARISTA Networks', 'arista'], ['Cisco Systems, Inc.', 'cisco'], ['Cisco Meraki', 'meraki'],
  ['HPE-Aruba', 'aruba'], ['HP', 'hp'], ['Hewlett-Packard', 'hp'], ['HPE', 'hpe'], ['Hewlett Packard Enterprise', 'hpe'],
  ['D-Link', 'd-link'], ['Dlink', 'd-link'], ['TP-Link', 'tp-link'], ['TPLINK', 'tp-link'],
  ['Alcatel-Lucent', 'alcatel-lucent'], ['ALE', 'alcatel-lucent'], ['Palo Alto Networks', 'palo-alto'],
  ['CheckPoint', 'check-point'], ['F5 Networks', 'f5'], ['pfSense', 'pfsense'], ['Ubiquiti UniFi', 'ubiquiti'],
])('%s is recognised', (typed, key) => expect(brandOf(typed)).toBe(key))

test('no logo rather than a wrong one', () => {
  for (const v of ['', 'Stormshield', 'Arubana', 'Male', 'Hpx', 'Point']) expect(brandOf(v)).toBeUndefined()
})

const dir = 'src/assets/brands/'
const svgs = readdirSync(dir).filter((f) => f.endsWith('.svg'))

test('every maker has its logo, listed with its origin', () => {
  const origins = readFileSync(dir + 'README.md', 'utf8')
  for (const b of brands) {
    expect(logoOf(b, false), b).toBeTruthy()
    expect(origins, b).toContain(`| \`${b}\` |`)
  }
  expect([...new Set(svgs.map((f) => f.replace(/(-dark)?\.svg$/, '')))].sort()).toEqual([...brands].sort())
})

test.each(svgs)('%s is only a drawing', (f) => {
  const svg = readFileSync(dir + f, 'utf8')
  expect([...new Set([...svg.matchAll(/<([a-zA-Z]+)/g)].map((m) => m[1]))].filter((t) => !['svg', 'path', 'rect', 'circle', 'ellipse', 'polygon', 'image'].includes(t ?? ''))).toEqual([])
  expect(svg).not.toMatch(/\son\w+=|href="(?!data:image\/png)/)
  expect(svg.length).toBeLessThan(25_000)
})
