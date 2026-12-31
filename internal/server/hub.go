package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Message is a server -> client WebSocket message.
type Message struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

// Hub fans messages out to connected shell and admin clients.
type Hub struct {
	log *slog.Logger

	mu      sync.Mutex
	clients map[*client]struct{}
}

type client struct {
	send    chan []byte
	shell   bool
	session string        // session token of a paired browser, if any
	kick    chan struct{} // closed to disconnect the client
}

// NewHub returns an empty hub.
func NewHub(log *slog.Logger) *Hub {
	return &Hub{log: log, clients: map[*client]struct{}{}}
}

// Broadcast sends a message to every client.
func (h *Hub) Broadcast(typ string, data any) { h.send(typ, data, false) }

// ToShell sends a message only to shell (TV) clients.
func (h *Hub) ToShell(typ string, data any) { h.send(typ, data, true) }

func (h *Hub) send(typ string, data any, shellOnly bool) {
	b, err := json.Marshal(Message{Type: typ, Data: data})
	if err != nil {
		h.log.Error("hub: marshal", "type", typ, "err", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if shellOnly && !c.shell {
			continue
		}
		select {
		case c.send <- b:
		default: // slow client; drop rather than block input handling
		}
	}
}

// Clients returns the number of connected clients.
func (h *Hub) Clients() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// Disconnect closes the connections of browsers whose session token is
// forgotten (gone reports true), so a forgotten phone stops getting updates.
func (h *Hub) Disconnect(gone func(session string) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.session != "" && gone(c.session) {
			close(c.kick)
			delete(h.clients, c)
		}
	}
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request, shell bool, session string) {
	conn, err := websocket.Accept(w, r, nil) // same-origin only
	if err != nil {
		return
	}
	c := &client{send: make(chan []byte, 64), shell: shell, session: session, kick: make(chan struct{})}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, c)
		h.mu.Unlock()
		conn.CloseNow()
	}()

	ctx := conn.CloseRead(r.Context())
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.kick:
			_ = conn.Close(websocket.StatusPolicyViolation, "this browser was signed out")
			return
		case b := <-c.send:
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Ping(pctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
