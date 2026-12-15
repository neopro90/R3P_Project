/**
 * Very small, dependency-free Markdown subset used for AI transcript bubbles.
 * It renders tokens through Vue text nodes (never v-html), so untrusted model
 * output cannot inject markup.
 */

export type MarkdownTokenType = 'text' | 'strong' | 'code'

export interface MarkdownInlineToken {
  type: MarkdownTokenType
  text: string
}

export type MarkdownBlock =
  | { type: 'paragraph'; tokens: MarkdownInlineToken[] }
  | { type: 'list'; items: MarkdownInlineToken[][] }
  | { type: 'code'; text: string }
  | { type: 'heading'; level: number; tokens: MarkdownInlineToken[] }

export function parseInlineMarkdown(text: string): MarkdownInlineToken[] {
  const value = text || ''
  const tokens: MarkdownInlineToken[] = []
  const pattern = /\*\*([^*\n]+)\*\*|`([^`\n]+)`/g
  let last = 0
  let match: RegExpExecArray | null

  while ((match = pattern.exec(value)) !== null) {
    if (match.index > last) {
      tokens.push({ type: 'text', text: value.slice(last, match.index) })
    }
    if (match[1] !== undefined) {
      tokens.push({ type: 'strong', text: match[1] })
    } else {
      tokens.push({ type: 'code', text: match[2] || '' })
    }
    last = pattern.lastIndex
  }
  if (last < value.length) {
    tokens.push({ type: 'text', text: value.slice(last) })
  }
  return tokens
}

export function parseMarkdownBlocks(text: string): MarkdownBlock[] {
  const lines = (text || '').replace(/\r\n?/g, '\n').split('\n')
  const blocks: MarkdownBlock[] = []
  let paragraph: string[] = []
  let list: MarkdownInlineToken[][] = []
  let code: string[] | null = null

  const flushParagraph = () => {
    if (!paragraph.length) return
    blocks.push({ type: 'paragraph', tokens: parseInlineMarkdown(paragraph.join('\n')) })
    paragraph = []
  }
  const flushList = () => {
    if (!list.length) return
    blocks.push({ type: 'list', items: list })
    list = []
  }

  for (const line of lines) {
    if (line.trimStart().startsWith('```')) {
      flushParagraph()
      flushList()
      if (code !== null) {
        blocks.push({ type: 'code', text: code.join('\n') })
        code = null
      } else {
        code = []
      }
      continue
    }
    if (code !== null) {
      code.push(line)
      continue
    }

    const heading = /^(#{1,6})\s+(.+)$/.exec(line)
    if (heading) {
      flushParagraph()
      flushList()
      blocks.push({
        type: 'heading',
        level: Math.min(heading[1].length, 4),
        tokens: parseInlineMarkdown(heading[2]),
      })
      continue
    }

    const bullet = /^\s*[-*+]\s+(.+)$/.exec(line)
    if (bullet) {
      flushParagraph()
      list.push(parseInlineMarkdown(bullet[1]))
      continue
    }

    if (!line.trim()) {
      flushParagraph()
      flushList()
      continue
    }
    flushList()
    paragraph.push(line)
  }

  if (code !== null) {
    blocks.push({ type: 'code', text: code.join('\n') })
  } else {
    flushParagraph()
    flushList()
  }
  return blocks
}
