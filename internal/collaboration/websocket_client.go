package collaboration

import (
	"log"
	"time"

	"github.com/gorilla/websocket"

	"collaborative-doc-quic/internal/models"
	"collaborative-doc-quic/internal/storage"
)

const (
	// Time allowed to write a message to the peer
	writeWait = 10 * time.Second

	// Time allowed to read the next pong message from the peer
	pongWait = 60 * time.Second

	// Send pings to peer with this period (must be less than pongWait)
	pingPeriod = (pongWait * 9) / 10

	// Maximum message size allowed from peer
	maxMessageSize = 512 * 1024 // 512KB
)

// ReadPump reads messages from the WebSocket connection
func (c *WebSocketClient) ReadPump(metadataDB *storage.MetadataDB, eventQueue *storage.EventQueue) {
	defer func() {
		c.Hub.Unregister <- c
		c.Conn.Close()
	}()

	// Configure connection
	c.Conn.SetReadDeadline(time.Now().Add(pongWait))
	c.Conn.SetPongHandler(func(string) error {
		c.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})
	c.Conn.SetReadLimit(maxMessageSize)

	for {
		var msg struct {
			Type      string            `json:"type"`
			Operation *models.Operation `json:"operation"`
		}

		if err := c.Conn.ReadJSON(&msg); err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("Client %s unexpected close: %v", c.ID, err)
			} else {
				log.Printf("Client %s read error (expected close): %v", c.ID, err)
			}
			break
		}

		log.Printf("Client %s received message type: %s", c.ID, msg.Type)

		if msg.Type == "operation" && msg.Operation != nil {
			log.Printf("Client %s broadcasting operation: %+v", c.ID, msg.Operation)
			// Send to hub for processing
			c.Hub.Broadcast <- msg.Operation

			// Save edit to metadata DB
			if err := metadataDB.AppendEdit(c.DocID, msg.Operation); err != nil {
				log.Printf("Warning: failed to append edit: %v", err)
			}

			// Enqueue event
			event := &storage.Event{
				Type: "operation",
				Data: map[string]interface{}{
					"documentId": c.DocID,
					"clientId":   msg.Operation.ClientID,
					"operation":  msg.Operation,
				},
			}
			if err := eventQueue.Enqueue(event); err != nil {
				log.Printf("Warning: failed to enqueue event: %v", err)
			}
		}
	}
}

// WritePump writes messages to the WebSocket connection
func (c *WebSocketClient) WritePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.Send:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// Hub closed the channel
				c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			if err := c.Conn.WriteMessage(websocket.TextMessage, message); err != nil {
				log.Printf("Client %s write error: %v", c.ID, err)
				return
			}

		case <-ticker.C:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

