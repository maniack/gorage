// A minimal Server-Sent Events reader over fetch: EventSource cannot send the
// Authorization header. Handles "event:" and "data:" fields, multi-line data
// and comments (heartbeats), and events split across chunks.

export interface SSEvent {
  event: string
  data: string
}

export class SSEParser {
  private buffer = ''
  private event = ''
  private data: string[] = []

  // push feeds decoded text and returns the events it completed.
  push(text: string): SSEvent[] {
    this.buffer += text
    const out: SSEvent[] = []
    let nl: number
    while ((nl = this.buffer.search(/\r\n|\r|\n/)) >= 0) {
      const line = this.buffer.slice(0, nl)
      this.buffer = this.buffer.slice(nl + (this.buffer.startsWith('\r\n', nl) ? 2 : 1))
      if (line === '') {
        if (this.data.length) out.push({ event: this.event || 'message', data: this.data.join('\n') })
        this.event = ''
        this.data = []
        continue
      }
      if (line.startsWith(':')) continue // comment / heartbeat
      const colon = line.indexOf(':')
      const field = colon < 0 ? line : line.slice(0, colon)
      const value = colon < 0 ? '' : line.slice(colon + 1).replace(/^ /, '')
      if (field === 'event') this.event = value
      else if (field === 'data') this.data.push(value)
    }
    return out
  }
}

export async function readEvents(body: ReadableStream<Uint8Array>, onEvent: (e: SSEvent) => void): Promise<void> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  const parser = new SSEParser()
  for (;;) {
    const { value, done } = await reader.read()
    if (done) return
    for (const e of parser.push(decoder.decode(value, { stream: true }))) onEvent(e)
  }
}
