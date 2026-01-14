package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ObjectStore stores document content as files
type ObjectStore struct {
	basePath string
	mu       sync.RWMutex
}

// NewObjectStore creates a new object store
func NewObjectStore(basePath string) (*ObjectStore, error) {
	store := &ObjectStore{
		basePath: basePath,
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(basePath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create object store directory: %w", err)
	}

	return store, nil
}

// SaveObject saves document content to disk
func (os *ObjectStore) SaveObject(docID string, content string) error {
	os.mu.Lock()
	defer os.mu.Unlock()

	filePath := filepath.Join(os.basePath, docID+".txt")
	
	// Write to temp file first, then rename (atomic operation)
	tempPath := filePath + ".tmp"
	if err := writeFile(tempPath, []byte(content), 0644); err != nil {
		return fmt.Errorf("failed to write object: %w", err)
	}

	if err := rename(tempPath, filePath); err != nil {
		return fmt.Errorf("failed to rename object file: %w", err)
	}

	return nil
}

// LoadObject loads document content from disk
func (os *ObjectStore) LoadObject(docID string) (string, error) {
	os.mu.RLock()
	defer os.mu.RUnlock()

	filePath := filepath.Join(os.basePath, docID+".txt")
	
	data, err := readFile(filePath)
	if err != nil {
		if isNotExist(err) {
			return "", nil // Document doesn't exist
		}
		return "", fmt.Errorf("failed to read object: %w", err)
	}

	return string(data), nil
}

// DeleteObject deletes document content
func (os *ObjectStore) DeleteObject(docID string) error {
	os.mu.Lock()
	defer os.mu.Unlock()

	filePath := filepath.Join(os.basePath, docID+".txt")
	if err := remove(filePath); err != nil && !isNotExist(err) {
		return fmt.Errorf("failed to delete object: %w", err)
	}

	return nil
}

// GetSize returns the size of a document
func (os *ObjectStore) GetSize(docID string) (int64, error) {
	os.mu.RLock()
	defer os.mu.RUnlock()

	filePath := filepath.Join(os.basePath, docID+".txt")
	
	info, err := stat(filePath)
	if err != nil {
		if isNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("failed to stat object: %w", err)
	}

	return info.Size(), nil
}

// Helper functions for easier testing/mocking
var (
	writeFile  = os.WriteFile
	readFile   = os.ReadFile
	remove     = os.Remove
	rename     = os.Rename
	stat       = os.Stat
	isNotExist = os.IsNotExist
)

