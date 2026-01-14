package models

import (
	"log"
	"sync"
	"time"
)

// Document represents a collaborative document
type Document struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Version   int       `json:"version"`
}

// Operation represents a text operation for OT
type Operation struct {
	Type         string         `json:"type"` // "insert", "delete", "retain"
	Position     int            `json:"position"`
	Text         string         `json:"text,omitempty"`
	Length       int            `json:"length,omitempty"`
	Version      int            `json:"version"`
	ClientID     string         `json:"clientId"`
	VectorClock  map[string]int `json:"vectorClock"`  // For causal ordering
	Timestamp    int64          `json:"timestamp"`    // Lamport timestamp
	SequenceNum  int            `json:"sequenceNum"`  // Client sequence number
}

// DocumentStore manages documents in memory
type DocumentStore struct {
	documents map[string]*Document
	mu        sync.RWMutex
}

// NewDocumentStore creates a new document store
func NewDocumentStore() *DocumentStore {
	return &DocumentStore{
		documents: make(map[string]*Document),
	}
}

// Create adds a new document
func (ds *DocumentStore) Create(doc *Document) error {
	ds.mu.Lock()
	defer ds.mu.Unlock()

	doc.CreatedAt = time.Now()
	doc.UpdatedAt = time.Now()
	doc.Version = 1

	ds.documents[doc.ID] = doc
	return nil
}

// Get retrieves a document by ID
func (ds *DocumentStore) Get(id string) (*Document, bool) {
	ds.mu.RLock()
	defer ds.mu.RUnlock()

	doc, exists := ds.documents[id]
	return doc, exists
}

// Update modifies an existing document
func (ds *DocumentStore) Update(id string, content string) (*Document, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()

	doc, exists := ds.documents[id]
	if !exists {
		return nil, nil
	}

	doc.Content = content
	doc.UpdatedAt = time.Now()
	doc.Version++

	return doc, nil
}

// Delete removes a document
func (ds *DocumentStore) Delete(id string) bool {
	ds.mu.Lock()
	defer ds.mu.Unlock()

	_, exists := ds.documents[id]
	if exists {
		delete(ds.documents, id)
	}
	return exists
}

// List returns all documents
func (ds *DocumentStore) List() []*Document {
	ds.mu.RLock()
	defer ds.mu.RUnlock()

	docs := make([]*Document, 0, len(ds.documents))
	for _, doc := range ds.documents {
		docs = append(docs, doc)
	}
	return docs
}

// ApplyOperation applies an OT operation to a document
func (ds *DocumentStore) ApplyOperation(docID string, op *Operation) (*Document, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()

	doc, exists := ds.documents[docID]
	if !exists {
		return nil, nil
	}

	oldContent := doc.Content
	// Apply the operation
	switch op.Type {
	case "insert":
		if op.Position <= len(doc.Content) {
			doc.Content = doc.Content[:op.Position] + op.Text + doc.Content[op.Position:]
			log.Printf("Applied INSERT: pos=%d, text='%s', oldLen=%d, newLen=%d, content='%s'",
				op.Position, op.Text, len(oldContent), len(doc.Content), doc.Content)
		} else {
			log.Printf("SKIPPED INSERT: pos=%d > contentLen=%d", op.Position, len(doc.Content))
		}
	case "delete":
		if op.Position+op.Length <= len(doc.Content) {
			doc.Content = doc.Content[:op.Position] + doc.Content[op.Position+op.Length:]
			log.Printf("Applied DELETE: pos=%d, len=%d, oldLen=%d, newLen=%d",
				op.Position, op.Length, len(oldContent), len(doc.Content))
		} else {
			log.Printf("SKIPPED DELETE: pos=%d + len=%d > contentLen=%d",
				op.Position, op.Length, len(doc.Content))
		}
	}

	doc.UpdatedAt = time.Now()
	doc.Version++

	return doc, nil
}

// TransformOperation transforms an operation against another (OT)
// This implements the transformation function from Operational Transformation theory
func TransformOperation(op1, op2 *Operation) *Operation {
	transformed := &Operation{
		Type:         op1.Type,
		Position:     op1.Position,
		Text:         op1.Text,
		Length:       op1.Length,
		Version:      op1.Version,
		ClientID:     op1.ClientID,
		VectorClock:  copyVectorClock(op1.VectorClock),
		Timestamp:    op1.Timestamp,
		SequenceNum:  op1.SequenceNum,
	}

	// OT Transformation rules based on operation types
	switch {
	case op1.Type == "insert" && op2.Type == "insert":
		// Both insert operations
		if op2.Position < op1.Position {
			// op2 inserted before op1, shift op1 position right
			transformed.Position += len(op2.Text)
		} else if op2.Position == op1.Position {
			// Same position - use client ID for tie-breaking (deterministic)
			if op2.ClientID < op1.ClientID {
				transformed.Position += len(op2.Text)
			}
		}

	case op1.Type == "insert" && op2.Type == "delete":
		// op1 is insert, op2 is delete
		if op2.Position <= op1.Position {
			if op2.Position + op2.Length <= op1.Position {
				// Delete is entirely before insert
				transformed.Position -= op2.Length
			} else {
				// Delete overlaps with insert position
				transformed.Position = op2.Position
			}
		}

	case op1.Type == "delete" && op2.Type == "insert":
		// op1 is delete, op2 is insert
		if op2.Position <= op1.Position {
			// Insert is before delete, shift delete position right
			transformed.Position += len(op2.Text)
		} else if op2.Position < op1.Position + op1.Length {
			// Insert is within delete range, increase delete length
			transformed.Length += len(op2.Text)
		}

	case op1.Type == "delete" && op2.Type == "delete":
		// Both delete operations
		if op2.Position + op2.Length <= op1.Position {
			// op2 deleted entirely before op1
			transformed.Position -= op2.Length
		} else if op2.Position < op1.Position {
			// op2 starts before op1
			overlap := min(op2.Position + op2.Length - op1.Position, op1.Length)
			transformed.Position = op2.Position
			transformed.Length -= overlap
		} else if op2.Position < op1.Position + op1.Length {
			// op2 starts within op1's range
			overlap := min(op1.Position + op1.Length - op2.Position, op2.Length)
			transformed.Length -= overlap
		}
	}

	// Ensure position is never negative
	if transformed.Position < 0 {
		transformed.Position = 0
	}

	// Ensure length is never negative
	if transformed.Length < 0 {
		transformed.Length = 0
	}

	return transformed
}

// CompareOperations determines the ordering of two operations
// Returns: -1 if op1 < op2, 0 if equal, 1 if op1 > op2
func CompareOperations(op1, op2 *Operation) int {
	// First compare by Lamport timestamp
	if op1.Timestamp < op2.Timestamp {
		return -1
	}
	if op1.Timestamp > op2.Timestamp {
		return 1
	}

	// If timestamps are equal, use client ID for deterministic ordering
	if op1.ClientID < op2.ClientID {
		return -1
	}
	if op1.ClientID > op2.ClientID {
		return 1
	}

	// If same client, use sequence number
	if op1.SequenceNum < op2.SequenceNum {
		return -1
	}
	if op1.SequenceNum > op2.SequenceNum {
		return 1
	}

	return 0
}

// HappensBefore checks if op1 causally happens before op2 using vector clocks
func HappensBefore(op1, op2 *Operation) bool {
	if op1.VectorClock == nil || op2.VectorClock == nil {
		return op1.Timestamp < op2.Timestamp
	}

	// op1 happens before op2 if:
	// 1. For all clients, op1.VC[client] <= op2.VC[client]
	// 2. There exists at least one client where op1.VC[client] < op2.VC[client]

	allLessOrEqual := true
	atLeastOneLess := false

	// Check all clients in op1's vector clock
	for client, count1 := range op1.VectorClock {
		count2, exists := op2.VectorClock[client]
		if !exists {
			count2 = 0
		}
		if count1 > count2 {
			allLessOrEqual = false
			break
		}
		if count1 < count2 {
			atLeastOneLess = true
		}
	}

	// Check clients only in op2's vector clock
	for client, count2 := range op2.VectorClock {
		if _, exists := op1.VectorClock[client]; !exists {
			if count2 > 0 {
				atLeastOneLess = true
			}
		}
	}

	return allLessOrEqual && atLeastOneLess
}

// AreConcurrent checks if two operations are concurrent (neither happens before the other)
func AreConcurrent(op1, op2 *Operation) bool {
	return !HappensBefore(op1, op2) && !HappensBefore(op2, op1)
}

// copyVectorClock creates a deep copy of a vector clock
func copyVectorClock(vc map[string]int) map[string]int {
	if vc == nil {
		return make(map[string]int)
	}
	copy := make(map[string]int, len(vc))
	for k, v := range vc {
		copy[k] = v
	}
	return copy
}

// min returns the minimum of two integers
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

