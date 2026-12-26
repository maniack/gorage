package api

import (
	"fmt"
	"net/http"
	"time"
)

// sseHeartbeat keeps proxies from closing an idle stream.
const sseHeartbeat = 25 * time.Second

// GET /events: the caller's live events as Server-Sent Events. The SPA
// reads it with fetch (EventSource cannot send the bearer token).
func (h *handlers) streamEvents(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	stream, cancel := h.hub.Subscribe(principal(r.Context()).User.ID)
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx-style proxies must not buffer the stream
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, "retry: 5000\n: connected\n\n"); err != nil || rc.Flush() != nil {
		return
	}
	beat := time.NewTicker(sseHeartbeat)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case m, ok := <-stream:
			if !ok {
				return // server shutting down
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", m.Type, m.Data); err != nil {
				return
			}
		case <-beat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		}
		if rc.Flush() != nil {
			return
		}
	}
}

// GET /dev/notifications (dev mode): what the bot would have sent.
func (h *handlers) devNotifications(w http.ResponseWriter, r *http.Request) {
	h.respond(w, r, http.StatusOK, map[string]any{"notifications": h.devSink.List()}, nil)
}
