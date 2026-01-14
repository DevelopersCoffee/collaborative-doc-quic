package collaboration

import (
	"sync"

	"collaborative-doc-quic/internal/models"
)

// WebSocketHubManager manages WebSocket hubs for all documents
type WebSocketHubManager struct {
	hubs  map[string]*WebSocketHub
	store *models.DocumentStore
	mu    sync.RWMutex
}

// NewWebSocketHubManager creates a new WebSocket hub manager
func NewWebSocketHubManager(store *models.DocumentStore) *WebSocketHubManager {
	return &WebSocketHubManager{
		hubs:  make(map[string]*WebSocketHub),
		store: store,
	}
}

// GetOrCreateHub gets or creates a hub for a document
func (m *WebSocketHubManager) GetOrCreateHub(docID string) *WebSocketHub {
	m.mu.Lock()
	defer m.mu.Unlock()

	hub, exists := m.hubs[docID]
	if !exists {
		hub = NewWebSocketHub(docID, m.store)
		m.hubs[docID] = hub
		go hub.Run()
	}

	return hub
}

// GetHub gets a hub for a document
func (m *WebSocketHubManager) GetHub(docID string) *WebSocketHub {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.hubs[docID]
}

// RemoveHub removes a hub
func (m *WebSocketHubManager) RemoveHub(docID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.hubs, docID)
}

