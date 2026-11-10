/** A run of text with SGR styling. */
export interface Segment {
  text: string
  fg?: string
  bg?: string
  bold?: boolean
  dim?: boolean
  italic?: boolean
  underline?: boolean
}

// eslint-disable-next-line no-control-regex
const SEQ = /\x1B\[([0-9;?]*)([@-~])/g
// eslint-disable-next-line no-control-regex
const ANY_ESC = /\x1B\[[0-9;?]*[ -/]*[@-~]/g

const BASIC = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white']

export function hasAnsi(s: string): boolean {
  return s.includes('\x1B[')
}

export function stripAnsi(s: string): string {
  return hasAnsi(s) ? s.replace(ANY_ESC, '') : s
}

function color256(n: number): string {
  if (n < 8)
    return `var(--ansi-${BASIC[n]})`
  if (n < 16)
    return `var(--ansi-bright-${BASIC[n - 8]})`
  if (n < 232) {
    const i = n - 16
    const c = (v: number) => (v === 0 ? 0 : 55 + v * 40)
    return `rgb(${c(Math.floor(i / 36))},${c(Math.floor(i / 6) % 6)},${c(i % 6)})`
  }
  const g = 8 + (n - 232) * 10
  return `rgb(${g},${g},${g})`
}

/** Splits text into styled segments, applying SGR codes and dropping other escapes. */
export function parseAnsi(s: string): Segment[] {
  if (!hasAnsi(s))
    return [{ text: s }]
  const out: Segment[] = []
  let style: Omit<Segment, 'text'> = {}
  let last = 0
  SEQ.lastIndex = 0
  let m: RegExpExecArray | null
  while ((m = SEQ.exec(s))) {
    if (m.index > last)
      out.push({ text: s.slice(last, m.index), ...style })
    last = SEQ.lastIndex
    if (m[2] !== 'm')
      continue
    const codes = (m[1] || '0').split(';').map(x => Number.parseInt(x, 10) || 0)
    for (let i = 0; i < codes.length; i++) {
      const c = codes[i]!
      if (c === 0)
        style = {}
      else if (c === 1)
        style.bold = true
      else if (c === 2)
        style.dim = true
      else if (c === 3)
        style.italic = true
      else if (c === 4)
        style.underline = true
      else if (c === 22)
        style.bold = style.dim = false
      else if (c === 23)
        style.italic = false
      else if (c === 24)
        style.underline = false
      else if (c >= 30 && c <= 37)
        style.fg = `var(--ansi-${BASIC[c - 30]})`
      else if (c >= 90 && c <= 97)
        style.fg = `var(--ansi-bright-${BASIC[c - 90]})`
      else if (c === 39)
        style.fg = undefined
      else if (c >= 40 && c <= 47)
        style.bg = `var(--ansi-${BASIC[c - 40]})`
      else if (c >= 100 && c <= 107)
        style.bg = `var(--ansi-bright-${BASIC[c - 100]})`
      else if (c === 49)
        style.bg = undefined
      else if ((c === 38 || c === 48) && codes[i + 1] === 5 && codes[i + 2] !== undefined) {
        const col = color256(codes[i + 2]!)
        if (c === 38)
          style.fg = col
        else
          style.bg = col
        i += 2
      }
      else if ((c === 38 || c === 48) && codes[i + 1] === 2 && codes.length >= i + 5) {
        const col = `rgb(${codes[i + 2]},${codes[i + 3]},${codes[i + 4]})`
        if (c === 38)
          style.fg = col
        else
          style.bg = col
        i += 4
      }
    }
  }
  if (last < s.length)
    out.push({ text: s.slice(last), ...style })
  return out.filter(x => x.text)
}
