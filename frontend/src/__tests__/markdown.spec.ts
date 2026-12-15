import { describe, expect, it } from 'vitest'
import { parseInlineMarkdown, parseMarkdownBlocks } from '@/utils/markdown'

describe('parseInlineMarkdown', () => {
  it('recognizes bold and inline code without dropping surrounding text', () => {
    expect(parseInlineMarkdown('Xin chào **root** và `!uptime`!')).toEqual([
      { type: 'text', text: 'Xin chào ' },
      { type: 'strong', text: 'root' },
      { type: 'text', text: ' và ' },
      { type: 'code', text: '!uptime' },
      { type: 'text', text: '!' },
    ])
  })

  it('leaves plain text intact', () => {
    expect(parseInlineMarkdown('hello')).toEqual([{ type: 'text', text: 'hello' }])
  })
})

describe('parseMarkdownBlocks', () => {
  it('parses paragraphs, bullets, headings and fenced code', () => {
    const blocks = parseMarkdownBlocks('**Hello**\n\n- one\n- `two`\n\n## Next\n```\n!uptime\n```')
    expect(blocks.map((block) => block.type)).toEqual(['paragraph', 'list', 'heading', 'code'])
    const list = blocks[1]
    expect(list.type).toBe('list')
    if (list.type === 'list') {
      expect(list.items).toHaveLength(2)
      expect(list.items[1][0]).toEqual({ type: 'code', text: 'two' })
    }
    const code = blocks[3]
    expect(code.type).toBe('code')
    if (code.type === 'code') {
      expect(code.text).toBe('!uptime')
    }
  })

  it('keeps unclosed fences as a code block without throwing', () => {
    const blocks = parseMarkdownBlocks('before\n```\nopen')
    expect(blocks.map((block) => block.type)).toEqual(['paragraph', 'code'])
  })
})
