import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { readChangelog, spans, type Span } from './changelog'

const plain = (text: string): Span => ({ text, bold: false, code: false })

test('reads versions, chapters, titles and lists', () => {
  const text = '# Journal\n\nIntro.\n\n## Non publié\n\n### Un sujet\n\n#### Ajouté\n\n- **Un** `code`\n- deux\n\nFin.\n\n## 1.0.0 (1 janvier 2027)\n\n- trois\n'
  expect(readChangelog(text)).toEqual([
    {
      title: 'Non publié',
      chapters: [
        {
          title: 'Un sujet',
          blocks: [
            { kind: 'title', spans: [plain('Ajouté')] },
            { kind: 'list', items: [[{ ...plain('Un'), bold: true }, plain(' '), { ...plain('code'), code: true }], [plain('deux')]] },
            { kind: 'text', spans: [plain('Fin.')] },
          ],
        },
      ],
    },
    { title: '1.0.0 (1 janvier 2027)', chapters: [{ title: '', blocks: [{ kind: 'list', items: [[plain('trois')]] }] }] },
  ])
})

test('bold code', () => {
  expect(spans('**`make`** x')).toEqual([{ text: 'make', bold: true, code: true }, plain(' x')])
})

test('an asterisk alone stays as written', () => {
  expect(spans("'BORNE-*' et 2 * 3")).toEqual([plain("'BORNE-*' et 2 * 3")])
})

test('the real changelog uses nothing else', () => {
  const releases = readChangelog(readFileSync('../CHANGELOG.md', 'utf8'))
  const chapters = releases.flatMap((r) => r.chapters)
  expect(chapters.length).toBeGreaterThan(10)
  const all: Span[] = chapters.flatMap((c) => c.blocks).flatMap((b) => (b.kind === 'list' ? b.items.flat() : b.spans))
  for (const s of all) if (!s.code) expect(s.text).not.toMatch(/\*\*|`|^#|\]\(/)
})
