package storage

import (
	"context"
	"log"
	"time"

	"collaborative-doc-quic/internal/models"
)

// CompactionWorker periodically compacts edits and saves to disk
type CompactionWorker struct {
	metadataDB   *MetadataDB
	objectStore  *ObjectStore
	eventQueue   *EventQueue
	docStore     *models.DocumentStore
	interval     time.Duration
	ctx          context.Context
	cancel       context.CancelFunc
}

// NewCompactionWorker creates a new compaction worker
func NewCompactionWorker(
	metadataDB *MetadataDB,
	objectStore *ObjectStore,
	eventQueue *EventQueue,
	docStore *models.DocumentStore,
	interval time.Duration,
) *CompactionWorker {
	ctx, cancel := context.WithCancel(context.Background())
	
	return &CompactionWorker{
		metadataDB:  metadataDB,
		objectStore: objectStore,
		eventQueue:  eventQueue,
		docStore:    docStore,
		interval:    interval,
		ctx:         ctx,
		cancel:      cancel,
	}
}

// Start begins the compaction worker
func (cw *CompactionWorker) Start() {
	log.Printf("Compaction worker started (interval: %v)", cw.interval)
	
	ticker := time.NewTicker(cw.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			cw.compact()
		case <-cw.ctx.Done():
			log.Println("Compaction worker stopped")
			return
		}
	}
}

// Stop stops the compaction worker
func (cw *CompactionWorker) Stop() {
	cw.cancel()
}

// compact performs compaction for all documents
func (cw *CompactionWorker) compact() {
	log.Println("Starting compaction cycle...")
	
	// Get all documents from in-memory store
	docs := cw.docStore.List()
	
	compacted := 0
	for _, doc := range docs {
		if err := cw.compactDocument(doc); err != nil {
			log.Printf("Error compacting document %s: %v", doc.ID, err)
		} else {
			compacted++
		}
	}
	
	log.Printf("Compaction cycle complete: %d documents compacted", compacted)
}

// compactDocument compacts a single document
func (cw *CompactionWorker) compactDocument(doc *models.Document) error {
	// Load metadata
	meta, err := cw.metadataDB.LoadMetadata(doc.ID)
	if err != nil {
		return err
	}

	// If metadata doesn't exist, create it
	if meta == nil {
		meta = &DocumentMetadata{
			ID:        doc.ID,
			Title:     doc.Title,
			CreatedAt: doc.CreatedAt,
			UpdatedAt: doc.UpdatedAt,
			Version:   doc.Version,
			EditCount: 0,
			Edits:     make([]*models.Operation, 0),
		}
	}

	// Check if there are edits to compact
	if len(meta.Edits) == 0 {
		// No edits, just update metadata
		meta.UpdatedAt = doc.UpdatedAt
		meta.Version = doc.Version
		return cw.metadataDB.SaveMetadata(meta)
	}

	log.Printf("Compacting document %s: %d edits", doc.ID, len(meta.Edits))

	// Save current document content to object store
	if err := cw.objectStore.SaveObject(doc.ID, doc.Content); err != nil {
		return err
	}

	// Get document size
	size, err := cw.objectStore.GetSize(doc.ID)
	if err != nil {
		return err
	}

	// Update metadata
	meta.UpdatedAt = doc.UpdatedAt
	meta.Version = doc.Version
	meta.Size = size
	meta.Edits = make([]*models.Operation, 0) // Clear edits after compaction

	// Save updated metadata
	if err := cw.metadataDB.SaveMetadata(meta); err != nil {
		return err
	}

	// Enqueue compaction event
	event := &Event{
		Type: "compaction",
		Data: map[string]interface{}{
			"documentId": doc.ID,
			"version":    doc.Version,
			"size":       size,
		},
	}
	if err := cw.eventQueue.Enqueue(event); err != nil {
		log.Printf("Warning: failed to enqueue compaction event: %v", err)
	}

	return nil
}

// ForceCompact forces immediate compaction of a specific document
func (cw *CompactionWorker) ForceCompact(docID string) error {
	doc, exists := cw.docStore.Get(docID)
	if !exists {
		return nil // Document doesn't exist
	}

	return cw.compactDocument(doc)
}

// ForceCompactAll forces immediate compaction of all documents
func (cw *CompactionWorker) ForceCompactAll() error {
	docs := cw.docStore.List()
	
	for _, doc := range docs {
		if err := cw.compactDocument(doc); err != nil {
			return err
		}
	}
	
	return nil
}

