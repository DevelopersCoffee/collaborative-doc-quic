package collaboration

import (
	"sync"

	"collaborative-doc-quic/internal/models"
)

// SessionManager manages all active collaboration sessions
type SessionManager struct {
	sessions map[string]*CollaborationSession
	mu       sync.RWMutex
	store    *models.DocumentStore
}

// NewSessionManager creates a new session manager
func NewSessionManager(store *models.DocumentStore) *SessionManager {
	return &SessionManager{
		sessions: make(map[string]*CollaborationSession),
		store:    store,
	}
}

// GetOrCreateSession gets an existing session or creates a new one
func (sm *SessionManager) GetOrCreateSession(docID string) *CollaborationSession {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	session, exists := sm.sessions[docID]
	if !exists {
		session = NewCollaborationSession(docID, sm.store)
		sm.sessions[docID] = session
	}

	return session
}

// GetSession retrieves a session by document ID
func (sm *SessionManager) GetSession(docID string) (*CollaborationSession, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	session, exists := sm.sessions[docID]
	return session, exists
}

// CloseSession closes and removes a session
func (sm *SessionManager) CloseSession(docID string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if session, exists := sm.sessions[docID]; exists {
		session.Close()
		delete(sm.sessions, docID)
	}
}

// GetActiveSessionCount returns the number of active sessions
func (sm *SessionManager) GetActiveSessionCount() int {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return len(sm.sessions)
}

// CleanupInactiveSessions removes sessions with no clients
func (sm *SessionManager) CleanupInactiveSessions() {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	for docID, session := range sm.sessions {
		if session.GetClientCount() == 0 {
			session.Close()
			delete(sm.sessions, docID)
		}
	}
}

