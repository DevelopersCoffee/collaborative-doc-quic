package collaboration

import (
	"encoding/json"
	"log"
	"sync"

	"github.com/gorilla/websocket"

	"collaborative-doc-quic/internal/models"
)

// WebSocketClient represents a WebSocket client
type WebSocketClient struct {
	ID     string
	Name   string
	DocID  string
	Conn   *websocket.Conn
	Send   chan []byte
	Hub    *WebSocketHub
}

// WebSocketHub manages WebSocket connections for a document
type WebSocketHub struct {
	DocumentID      string
	Clients         map[string]*WebSocketClient
	Broadcast       chan *models.Operation
	Register        chan *WebSocketClient
	Unregister      chan *WebSocketClient
	Store           *models.DocumentStore
	mu              sync.RWMutex
	lamportClock    int64
	vectorClock     map[string]int
	clientSequences map[string]int
	history         []*models.Operation
}

// NewWebSocketHub creates a new WebSocket hub
func NewWebSocketHub(docID string, store *models.DocumentStore) *WebSocketHub {
	return &WebSocketHub{
		DocumentID:      docID,
		Clients:         make(map[string]*WebSocketClient),
		Broadcast:       make(chan *models.Operation, 256),
		Register:        make(chan *WebSocketClient),
		Unregister:      make(chan *WebSocketClient),
		Store:           store,
		vectorClock:     make(map[string]int),
		clientSequences: make(map[string]int),
		history:         make([]*models.Operation, 0),
	}
}

// Run starts the hub
func (h *WebSocketHub) Run() {
	for {
		select {
		case client := <-h.Register:
			h.mu.Lock()
			h.Clients[client.ID] = client
			h.mu.Unlock()
			log.Printf("Client %s (%s) registered to document %s. Total: %d", client.ID, client.Name, h.DocumentID, len(h.Clients))
			// Notify all clients about the new client
			h.BroadcastClientJoin(client)

		case client := <-h.Unregister:
			h.mu.Lock()
			clientName := ""
			if c, ok := h.Clients[client.ID]; ok {
				clientName = c.Name
				delete(h.Clients, client.ID)
				close(client.Send)
			}
			h.mu.Unlock()
			log.Printf("Client %s (%s) unregistered from document %s. Total: %d", client.ID, clientName, h.DocumentID, len(h.Clients))
			// Notify all clients about the client leaving
			if clientName != "" {
				h.BroadcastClientLeave(client.ID, clientName)
			}

		case op := <-h.Broadcast:
			h.processOperation(op)
		}
	}
}

// processOperation processes and broadcasts an operation
func (h *WebSocketHub) processOperation(op *models.Operation) {
	log.Printf("Hub processing operation for document %s: type=%s, clientID=%s, position=%d",
		h.DocumentID, op.Type, op.ClientID, op.Position)

	h.mu.Lock()

	// Update Lamport clock
	if op.Timestamp > h.lamportClock {
		h.lamportClock = op.Timestamp
	}
	h.lamportClock++
	op.Timestamp = h.lamportClock

	// Update vector clock
	if op.VectorClock == nil {
		op.VectorClock = make(map[string]int)
	}
	h.vectorClock[op.ClientID]++
	op.VectorClock[op.ClientID] = h.vectorClock[op.ClientID]

	// Update client sequence number
	h.clientSequences[op.ClientID]++
	op.SequenceNum = h.clientSequences[op.ClientID]

	// Transform operation against concurrent operations in history
	transformedOp := h.transformAgainstHistory(op)

	// Apply transformed operation to document
	doc, err := h.Store.ApplyOperation(h.DocumentID, transformedOp)
	if err != nil {
		log.Printf("Error applying operation: %v", err)
		h.mu.Unlock()
		return
	}
	if doc == nil {
		log.Printf("Document %s not found", h.DocumentID)
		h.mu.Unlock()
		return
	}

	// Add to history
	h.history = append(h.history, transformedOp)

	// Trim history if too large
	if len(h.history) > 1000 {
		h.history = h.history[len(h.history)-1000:]
	}

	clients := make([]*WebSocketClient, 0, len(h.Clients))
	for _, client := range h.Clients {
		clients = append(clients, client)
	}

	h.mu.Unlock()

	// Broadcast to all clients
	message, err := json.Marshal(map[string]interface{}{
		"type":      "operation",
		"operation": transformedOp,
	})
	if err != nil {
		log.Printf("Error marshaling operation: %v", err)
		return
	}

	log.Printf("Broadcasting operation to %d clients", len(clients))
	for _, client := range clients {
		select {
		case client.Send <- message:
			log.Printf("Sent operation to client %s", client.ID)
		default:
			log.Printf("Client %s send buffer full, closing", client.ID)
			close(client.Send)
			h.mu.Lock()
			delete(h.Clients, client.ID)
			h.mu.Unlock()
		}
	}
}

// transformAgainstHistory transforms an operation against concurrent operations
func (h *WebSocketHub) transformAgainstHistory(op *models.Operation) *models.Operation {
	transformed := op

	for _, histOp := range h.history {
		if models.AreConcurrent(op, histOp) {
			transformed = models.TransformOperation(transformed, histOp)
		}
	}

	return transformed
}

// SendDocumentState sends the current document to a client
func (h *WebSocketHub) SendDocumentState(client *WebSocketClient) {
	doc, exists := h.Store.Get(h.DocumentID)
	if !exists {
		log.Printf("Document %s not found", h.DocumentID)
		return
	}

	// Get list of active clients
	h.mu.RLock()
	activeClients := make([]map[string]string, 0, len(h.Clients))
	for _, c := range h.Clients {
		activeClients = append(activeClients, map[string]string{
			"id":   c.ID,
			"name": c.Name,
		})
	}
	h.mu.RUnlock()

	message, err := json.Marshal(map[string]interface{}{
		"type":          "init",
		"document":      doc,
		"activeClients": activeClients,
	})
	if err != nil {
		log.Printf("Error marshaling init message: %v", err)
		return
	}

	select {
	case client.Send <- message:
	default:
		log.Printf("Client %s send buffer full", client.ID)
	}
}

// BroadcastClientJoin notifies all clients when a new client joins
func (h *WebSocketHub) BroadcastClientJoin(client *WebSocketClient) {
	h.mu.RLock()
	clients := make([]*WebSocketClient, 0, len(h.Clients))
	for _, c := range h.Clients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()

	message, err := json.Marshal(map[string]interface{}{
		"type": "client_join",
		"client": map[string]string{
			"id":   client.ID,
			"name": client.Name,
		},
	})
	if err != nil {
		log.Printf("Error marshaling client join message: %v", err)
		return
	}

	for _, c := range clients {
		select {
		case c.Send <- message:
		default:
			log.Printf("Client %s send buffer full", c.ID)
		}
	}
}

// BroadcastClientLeave notifies all clients when a client leaves
func (h *WebSocketHub) BroadcastClientLeave(clientID string, clientName string) {
	h.mu.RLock()
	clients := make([]*WebSocketClient, 0, len(h.Clients))
	for _, c := range h.Clients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()

	message, err := json.Marshal(map[string]interface{}{
		"type": "client_leave",
		"client": map[string]string{
			"id":   clientID,
			"name": clientName,
		},
	})
	if err != nil {
		log.Printf("Error marshaling client leave message: %v", err)
		return
	}

	for _, c := range clients {
		select {
		case c.Send <- message:
		default:
			log.Printf("Client %s send buffer full", c.ID)
		}
	}
}

