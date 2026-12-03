package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/event"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin:     func(_ *http.Request) bool { return true },
}

type wsClient struct {
	principal *auth.Principal
	send      chan []byte
}

// WSHub fans out EventBus messages to authenticated WebSocket clients respecting org isolation.
type WSHub struct {
	mu      sync.RWMutex
	clients map[*wsClient]struct{}
	unsub   func()
}

func NewWSHub(bus event.Bus) *WSHub {
	hub := &WSHub{
		clients: make(map[*wsClient]struct{}),
	}
	ch, unsub := bus.Subscribe("ws-hub", 4096)
	hub.unsub = unsub
	go hub.run(ch)
	return hub
}

func (h *WSHub) Close() {
	if h.unsub != nil {
		h.unsub()
	}
	h.mu.Lock()
	for c := range h.clients {
		close(c.send)
		delete(h.clients, c)
	}
	h.mu.Unlock()
}

func (h *WSHub) run(ch <-chan event.Envelope) {
	for ev := range ch {
		payload, err := json.Marshal(ev)
		if err != nil {
			continue
		}
		h.mu.RLock()
		for c := range h.clients {
			if !c.principal.CanAccessOrgPath(ev.OrgPath) {
				continue
			}
			select {
			case c.send <- payload:
			default:
				// Drop message for slow browser tab to protect hub
			}
		}
		h.mu.RUnlock()
	}
}

func (h *WSHub) HandleWS(c *gin.Context) {
	p := auth.Current(c)
	if p == nil {
		Fail(c, http.StatusUnauthorized, "未认证")
		return
	}
	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		slog.Debug("ws upgrade failed", slog.Any("err", err))
		return
	}

	client := &wsClient{
		principal: p,
		send:      make(chan []byte, 256),
	}
	h.mu.Lock()
	h.clients[client] = struct{}{}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if _, ok := h.clients[client]; ok {
			delete(h.clients, client)
			close(client.send)
		}
		h.mu.Unlock()
		_ = conn.Close()
	}()

	// Writer goroutine
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case msg, ok := <-client.send:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if !ok {
					_ = conn.WriteMessage(websocket.CloseMessage, []byte{})
					return
				}
				if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
					return
				}
			case <-ticker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					return
				}
			}
		}
	}()

	// Reader loop to consume pongs and detect disconnect
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
	}
	<-done
}
