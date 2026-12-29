import type { ApiClient } from '../api/client'
import type { ChatMessage, Conversation } from '../api/types'

export interface NewMessage {
  body: string
  offer_amount?: string
}

export function conversationsApi(api: ApiClient) {
  return {
    list: () => api.get<{ conversations: Conversation[] }>('/conversations').then((r) => r.conversations),
    get: (id: number) => api.get<Conversation>(`/conversations/${id}`),
    messages: (id: number, cursor?: string | null) =>
      api.get<{ messages: ChatMessage[]; next_cursor: string | null }>(`/conversations/${id}/messages` + (cursor ? `?cursor=${encodeURIComponent(cursor)}` : '')),
    send: (id: number, m: NewMessage) => api.post<ChatMessage>(`/conversations/${id}/messages`, m),
    accept: (id: number, messageId: number) => api.post<ChatMessage>(`/conversations/${id}/messages/${messageId}/accept`),
    start: (listingId: number, m: NewMessage) => api.post<{ conversation_id: number; message: ChatMessage }>(`/listings/${listingId}/conversations`, m),
  }
}
