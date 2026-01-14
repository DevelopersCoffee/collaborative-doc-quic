package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"collaborative-doc-quic/internal/models"
)

// MetadataDB stores document metadata and edit history
type MetadataDB struct {
	basePath string
	mu       sync.RWMutex
}

// DocumentMetadata represents metadata stored in the DB
type DocumentMetadata struct {
	ID        string                `json:"id"`
	Title     string                `json:"title"`
	CreatedAt time.Time             `json:"createdAt"`
	UpdatedAt time.Time             `json:"updatedAt"`
	Version   int                   `json:"version"`
	Size      int64                 `json:"size"`
	EditCount int                   `json:"editCount"`
	Edits     []*models.Operation   `json:"edits"` // Recent edits before compaction
}

// NewMetadataDB creates a new metadata database
func NewMetadataDB(basePath string) (*MetadataDB, error) {
	db := &MetadataDB{
		basePath: basePath,
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(basePath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create metadata directory: %w", err)
	}

	return db, nil
}

// SaveMetadata saves document metadata to disk
func (db *MetadataDB) SaveMetadata(meta *DocumentMetadata) error {
	db.mu.Lock()
	defer db.mu.Unlock()

	filePath := filepath.Join(db.basePath, meta.ID+".json")
	
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal metadata: %w", err)
	}

	// Write to temp file first, then rename (atomic operation)
	tempPath := filePath + ".tmp"
	if err := os.WriteFile(tempPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write metadata: %w", err)
	}

	if err := os.Rename(tempPath, filePath); err != nil {
		return fmt.Errorf("failed to rename metadata file: %w", err)
	}

	return nil
}

// LoadMetadata loads document metadata from disk
func (db *MetadataDB) LoadMetadata(docID string) (*DocumentMetadata, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	filePath := filepath.Join(db.basePath, docID+".json")
	
	data, err := os.ReadFile(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // Document doesn't exist
		}
		return nil, fmt.Errorf("failed to read metadata: %w", err)
	}

	var meta DocumentMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("failed to unmarshal metadata: %w", err)
	}

	return &meta, nil
}

// AppendEdit appends an edit to the document's edit history
func (db *MetadataDB) AppendEdit(docID string, op *models.Operation) error {
	meta, err := db.LoadMetadata(docID)
	if err != nil {
		return err
	}
	if meta == nil {
		return fmt.Errorf("document not found: %s", docID)
	}

	meta.Edits = append(meta.Edits, op)
	meta.EditCount++
	meta.UpdatedAt = time.Now()
	meta.Version++

	return db.SaveMetadata(meta)
}

// ClearEdits clears the edit history (after compaction)
func (db *MetadataDB) ClearEdits(docID string) error {
	meta, err := db.LoadMetadata(docID)
	if err != nil {
		return err
	}
	if meta == nil {
		return fmt.Errorf("document not found: %s", docID)
	}

	meta.Edits = make([]*models.Operation, 0)
	return db.SaveMetadata(meta)
}

// ListDocuments lists all document IDs
func (db *MetadataDB) ListDocuments() ([]string, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	files, err := os.ReadDir(db.basePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory: %w", err)
	}

	var docIDs []string
	for _, file := range files {
		if !file.IsDir() && filepath.Ext(file.Name()) == ".json" {
			docID := file.Name()[:len(file.Name())-5] // Remove .json extension
			docIDs = append(docIDs, docID)
		}
	}

	return docIDs, nil
}

// DeleteMetadata deletes document metadata
func (db *MetadataDB) DeleteMetadata(docID string) error {
	db.mu.Lock()
	defer db.mu.Unlock()

	filePath := filepath.Join(db.basePath, docID+".json")
	if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to delete metadata: %w", err)
	}

	return nil
}

// Get is an alias for LoadMetadata for consistency
func (db *MetadataDB) Get(docID string) (*DocumentMetadata, error) {
	return db.LoadMetadata(docID)
}

// ListAll returns all document metadata
func (db *MetadataDB) ListAll() ([]*DocumentMetadata, error) {
	docIDs, err := db.ListDocuments()
	if err != nil {
		return nil, err
	}

	var metadataList []*DocumentMetadata
	for _, docID := range docIDs {
		meta, err := db.LoadMetadata(docID)
		if err != nil {
			return nil, err
		}
		if meta != nil {
			metadataList = append(metadataList, meta)
		}
	}

	return metadataList, nil
}

