package httpapi

import (
	"context"
	"net/http"

	"github.com/coder/websocket"
)

func (h *Handler) statusWebSocket(w http.ResponseWriter, r *http.Request) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: []string{r.Header.Get("Origin")},
	})
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	client, err := h.statusHub.Register(user)
	if err != nil {
		_ = conn.Close(websocket.StatusInternalError, "unable to register client")
		return
	}
	defer h.statusHub.Unregister(client)

	conn.SetReadLimit(1024)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	readDone := make(chan struct{})

	go func() {
		defer close(readDone)

		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-readDone:
			return
		case message, open := <-client.Messages():
			if !open {
				return
			}

			if err := conn.Write(ctx, websocket.MessageText, message); err != nil {
				return
			}
		}
	}
}
