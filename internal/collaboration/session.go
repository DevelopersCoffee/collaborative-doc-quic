package collaboration

import (
	"context"
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
	"collaborative-doc-quic/internal/models"
)

// Client represents a connected user
type Client struct {
	ID       string
	Stream   quic.Stream
	DocID    string
	LastSeen time.Time
}

// CollaborationSession manages real-time collaboration for a document
type CollaborationSession struct {
	DocumentID      string
	Clients         map[string]*Client
	mu              sync.RWMutex
	store           *models.DocumentStore
	opQueue         chan *models.Operation
	ctx             context.Context
	cancel          context.CancelFunc
	history         []*models.Operation      // Operation history for transformation
	vectorClock     map[string]int           // Session vector clock
	lamportClock    int64                    // Lamport timestamp
	clientSequences map[string]int           // Per-client sequence numbers
}

// NewCollaborationSession creates a new collaboration session
func NewCollaborationSession(docID string, store *models.DocumentStore) *CollaborationSession {
	ctx, cancel := context.WithCancel(context.Background())
	session := &CollaborationSession{
		DocumentID:      docID,
		Clients:         make(map[string]*Client),
		store:           store,
		opQueue:         make(chan *models.Operation, 1000),
		ctx:             ctx,
		cancel:          cancel,
		history:         make([]*models.Operation, 0, 1000),
		vectorClock:     make(map[string]int),
		lamportClock:    0,
		clientSequences: make(map[string]int),
	}

	go session.processOperations()
	return session
}

// AddClient adds a new client to the session
func (s *CollaborationSession) AddClient(clientID string, stream quic.Stream) {
	s.mu.Lock()
	defer s.mu.Unlock()

	client := &Client{
		ID:       clientID,
		Stream:   stream,
		DocID:    s.DocumentID,
		LastSeen: time.Now(),
	}

	s.Clients[clientID] = client
	log.Printf("Client %s joined document %s. Total clients: %d", clientID, s.DocumentID, len(s.Clients))

	// Send current document state to new client
	go s.sendDocumentState(client)
}

// RemoveClient removes a client from the session
func (s *CollaborationSession) RemoveClient(clientID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if client, exists := s.Clients[clientID]; exists {
		client.Stream.Close()
		delete(s.Clients, clientID)
		log.Printf("Client %s left document %s. Total clients: %d", clientID, s.DocumentID, len(s.Clients))
	}
}

// BroadcastOperation sends an operation to all clients except the sender
func (s *CollaborationSession) BroadcastOperation(op *models.Operation, senderID string) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, err := json.Marshal(map[string]interface{}{
		"type":      "operation",
		"operation": op,
	})
	if err != nil {
		log.Printf("Error marshaling operation: %v", err)
		return
	}

	for clientID, client := range s.Clients {
		if clientID != senderID {
			go func(c *Client) {
				if _, err := c.Stream.Write(data); err != nil {
					log.Printf("Error sending to client %s: %v", c.ID, err)
					s.RemoveClient(c.ID)
				}
			}(client)
		}
	}
}

// HandleOperation processes an incoming operation
func (s *CollaborationSession) HandleOperation(op *models.Operation) {
	select {
	case s.opQueue <- op:
	case <-s.ctx.Done():
		return
	default:
		log.Printf("Operation queue full, dropping operation")
	}
}

// processOperations processes operations from the queue with proper OT
func (s *CollaborationSession) processOperations() {
	for {
		select {
		case op := <-s.opQueue:
			s.mu.Lock()

			// Update Lamport clock
			if op.Timestamp > s.lamportClock {
				s.lamportClock = op.Timestamp
			}
			s.lamportClock++
			op.Timestamp = s.lamportClock

			// Update vector clock
			if op.VectorClock == nil {
				op.VectorClock = make(map[string]int)
			}
			s.vectorClock[op.ClientID]++
			op.VectorClock[op.ClientID] = s.vectorClock[op.ClientID]

			// Update client sequence number
			s.clientSequences[op.ClientID]++
			op.SequenceNum = s.clientSequences[op.ClientID]

			// Transform operation against concurrent operations in history
			transformedOp := s.transformAgainstHistory(op)

			// Apply transformed operation to document
			doc, err := s.store.ApplyOperation(s.DocumentID, transformedOp)
			if err != nil {
				log.Printf("Error applying operation: %v", err)
				s.mu.Unlock()
				continue
			}
			if doc == nil {
				log.Printf("Document %s not found", s.DocumentID)
				s.mu.Unlock()
				continue
			}

			// Add to history
			s.history = append(s.history, transformedOp)

			// Trim history if too large (keep last 1000 operations)
			if len(s.history) > 1000 {
				s.history = s.history[len(s.history)-1000:]
			}

			s.mu.Unlock()

			// Broadcast to all clients
			s.BroadcastOperation(transformedOp, op.ClientID)

		case <-s.ctx.Done():
			return
		}
	}
}

// transformAgainstHistory transforms an operation against concurrent operations in history
func (s *CollaborationSession) transformAgainstHistory(op *models.Operation) *models.Operation {
	transformed := op

	// Find concurrent operations in history
	for _, histOp := range s.history {
		// Check if operations are concurrent
		if models.AreConcurrent(op, histOp) {
			// Transform op against histOp
			transformed = models.TransformOperation(transformed, histOp)
			log.Printf("Transformed operation from client %s against concurrent op from client %s",
				op.ClientID, histOp.ClientID)
		}
	}

	return transformed
}

// sendDocumentState sends the current document to a client
func (s *CollaborationSession) sendDocumentState(client *Client) {
	doc, exists := s.store.Get(s.DocumentID)
	if !exists {
		log.Printf("Document %s not found", s.DocumentID)
		return
	}

	data, err := json.Marshal(map[string]interface{}{
		"type":     "init",
		"document": doc,
	})
	if err != nil {
		log.Printf("Error marshaling document: %v", err)
		return
	}

	if _, err := client.Stream.Write(data); err != nil {
		log.Printf("Error sending document state to client %s: %v", client.ID, err)
		s.RemoveClient(client.ID)
	}
}

// GetClientCount returns the number of active clients
func (s *CollaborationSession) GetClientCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.Clients)
}

// Close closes the session
func (s *CollaborationSession) Close() {
	s.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, client := range s.Clients {
		client.Stream.Close()
	}
	s.Clients = make(map[string]*Client)
}

