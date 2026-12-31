import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'

const css = readFileSync('src/style.css', 'utf8')

function variables(selector: string): Record<string, string> {
  const block = css.split(selector + ' {')[1]?.split('}')[0] ?? ''
  return Object.fromEntries([...block.matchAll(/--([\w-]+): (#\w{6})/g)].map((m) => [m[1], m[2]]))
}

function luminance(hex: string): number {
  const [r = 0, g = 0, b = 0] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(a: string, b: string): number {
  const [low = 0, high = 0] = [luminance(a), luminance(b)].sort((x, y) => x - y)
  return (high + 0.05) / (low + 0.05)
}

const themes = {
  light: variables(':root'),
  dark: variables(":root[data-theme='dark']"),
}

test('the automatic dark theme equals the chosen one', () => {
  expect(variables(":root:not([data-theme='light'])")).toEqual(themes.dark)
  expect(Object.keys(themes.dark)).toEqual(Object.keys(themes.light))
})

test.each(Object.entries(themes))('text is readable in the %s theme', (_, v) => {
  const pairs = [
    ['text', 'bg'], ['text', 'surface'], ['text-soft', 'bg'], ['text-soft', 'surface'],
    ['accent', 'surface'], ['on-accent', 'accent'], ['danger', 'danger-bg'],
    ['warning', 'warning-bg'], ['success', 'success-bg'],
    // The states: on the plan, and the symbol inside.
    ['up', 'bg'], ['down', 'bg'], ['cut', 'bg'], ['idle', 'bg'], ['on-up', 'up'], ['on-down', 'down'], ['on-cut', 'cut'], ['on-idle', 'idle'],
    ['up', 'surface'], ['down', 'surface'], ['cut', 'surface'], ['link', 'bg'],
  ] as const
  for (const [fg, bg] of pairs) {
    expect(contrast(v[fg] ?? '', v[bg] ?? ''), `${fg} on ${bg}`).toBeGreaterThanOrEqual(4.5)
  }
  // Thick lines, whose figures are written in the colour of the text.
  for (const c of ['load-low', 'load-mid', 'load-high']) expect(contrast(v[c] ?? '', v['bg'] ?? ''), c).toBeGreaterThanOrEqual(3)
  // Outlines of the fields.
  expect(contrast(v['border'] ?? '', v['bg'] ?? '')).toBeGreaterThanOrEqual(3)
})
