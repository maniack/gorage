import { describe, expect, it } from 'vitest'
import { SSEParser } from './sse'

describe('SSE parser', () => {
  it('parses events, skips comments and joins multi-line data', () => {
    const p = new SSEParser()
    expect(p.push('retry: 5000\n: connected\n\nevent: notification\ndata: {"a":1}\n\n: ping\n\ndata: one\ndata: two\n\n')).toEqual([
      { event: 'notification', data: '{"a":1}' },
      { event: 'message', data: 'one\ntwo' },
    ])
  })

  it('handles events split across chunks and CRLF', () => {
    const p = new SSEParser()
    expect(p.push('event: noti')).toEqual([])
    expect(p.push('fication\r\ndata: x')).toEqual([])
    expect(p.push('\r\n\r\n')).toEqual([{ event: 'notification', data: 'x' }])
  })
})
