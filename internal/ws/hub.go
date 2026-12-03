package ws

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"go-starter/internal/progress"
)

const (
	dashboardChannel = "*"
	writeWait        = 10 * time.Second
	pongWait         = 60 * time.Second
	pingPeriod       = (pongWait * 9) / 10
	sendBufferSize   = 64
)

var Upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(*http.Request) bool {
		return true
	},
}

// Client represents an active WebSocket subscriber.
type Client struct {
	hub     *Hub
	channel string
	conn    *websocket.Conn
	send    chan []byte
}

// Hub manages WebSocket subscriptions per job_id and for the global dashboard.
type Hub struct {
	mu       sync.RWMutex
	channels map[string]map[*Client]struct{}
	log      *slog.Logger
}

// NewHub creates a WebSocket progress hub.
func NewHub(log *slog.Logger) *Hub {
	return &Hub{
		channels: make(map[string]map[*Client]struct{}),
		log:      log,
	}
}

// SubscribeJob registers a WebSocket connection for a specific job_id and optionally pushes an initial snapshot.
func (h *Hub) SubscribeJob(jobID string, conn *websocket.Conn, initial *progress.JobProgress) {
	h.subscribe(jobID, conn, initial)
}

// SubscribeDashboard registers a WebSocket connection for updates across all jobs.
func (h *Hub) SubscribeDashboard(conn *websocket.Conn) {
	h.subscribe(dashboardChannel, conn, nil)
}

func (h *Hub) subscribe(channel string, conn *websocket.Conn, initial *progress.JobProgress) {
	client := &Client{
		hub:     h,
		channel: channel,
		conn:    conn,
		send:    make(chan []byte, sendBufferSize),
	}

	h.mu.Lock()
	if h.channels[channel] == nil {
		h.channels[channel] = make(map[*Client]struct{})
	}
	h.channels[channel][client] = struct{}{}
	h.mu.Unlock()

	if initial != nil {
		if payload, err := json.Marshal(initial); err == nil {
			select {
			case client.send <- payload:
			default:
			}
		}
	}

	go client.writePump()
	client.readPump()
}

func (h *Hub) unregister(client *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	clients, ok := h.channels[client.channel]
	if !ok {
		return
	}
	if _, exists := clients[client]; exists {
		delete(clients, client)
		close(client.send)
		if len(clients) == 0 {
			delete(h.channels, client.channel)
		}
	}
}

// Broadcast sends a JobProgress update to subscribers of progress.JobID and global dashboard subscribers.
func (h *Hub) Broadcast(prog progress.JobProgress) {
	payload, err := json.Marshal(prog)
	if err != nil {
		if h.log != nil {
			h.log.Error("marshal websocket job progress", slog.Any("error", err))
		}
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, ch := range []string{prog.JobID, dashboardChannel} {
		for client := range h.channels[ch] {
			select {
			case client.send <- payload:
			default:
				// Drop slow subscriber message rather than blocking email workers.
			}
		}
	}
}

func (c *Client) readPump() {
	defer func() {
		c.hub.unregister(c)
		_ = c.conn.Close()
	}()

	c.conn.SetReadLimit(512)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			break
		}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
