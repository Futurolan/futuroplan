// Reads the few Markdown forms used by CHANGELOG.md. The text is shown as text,
// never as HTML.

/** A piece of a line. */
export interface Span {
  text: string
  bold: boolean
  code: boolean
}
export type Block = { kind: 'title' | 'text'; spans: Span[] } | { kind: 'list'; items: Span[][] }
export interface Chapter {
  title: string
  blocks: Block[]
}
/** What a version of the application changed: « Non publié » or « 1.0.0 (date) ». */
export interface Release {
  title: string
  chapters: Chapter[]
}

export function spans(line: string): Span[] {
  return line
    .split(/(\*\*.+?\*\*)/)
    .map((t) => (/^\*\*.+\*\*$/.test(t) ? { text: t.slice(2, -2), bold: true } : { text: t, bold: false }))
    .flatMap(({ text, bold }) =>
      text
        .split(/(`[^`]+`)/)
        .filter(Boolean)
        .map((t) => (/^`.+`$/.test(t) ? { text: t.slice(1, -1), bold, code: true } : { text: t, bold, code: false })),
    )
}

export function readChangelog(text: string): Release[] {
  const releases: Release[] = []
  /** The chapter being read. Without a « ### » title, it has the one of the release. */
  const chapter = (): Chapter | undefined => {
    const release = releases.at(-1)
    if (release && !release.chapters.length) release.chapters.push({ title: '', blocks: [] })
    return release?.chapters.at(-1)
  }
  for (const line of text.split('\n').map((l) => l.trim())) {
    if (line.startsWith('## ')) releases.push({ title: line.slice(3), chapters: [] })
    else if (line.startsWith('### ')) releases.at(-1)?.chapters.push({ title: line.slice(4), blocks: [] })
    else if (line) {
      const blocks = chapter()?.blocks
      const last = blocks?.at(-1)
      if (!line.startsWith('- ')) blocks?.push(line.startsWith('#### ') ? { kind: 'title', spans: spans(line.slice(5)) } : { kind: 'text', spans: spans(line) })
      else if (last?.kind === 'list') last.items.push(spans(line.slice(2)))
      else blocks?.push({ kind: 'list', items: [spans(line.slice(2))] })
    }
  }
  return releases
}
