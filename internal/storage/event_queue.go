package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Event represents an event in the queue
type Event struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"` // "operation", "join", "leave", "save"
	Timestamp time.Time              `json:"timestamp"`
	Data      map[string]interface{} `json:"data"`
}

// EventQueue is a file-based message queue for events
type EventQueue struct {
	basePath string
	mu       sync.RWMutex
	sequence int64
}

// NewEventQueue creates a new event queue
func NewEventQueue(basePath string) (*EventQueue, error) {
	queue := &EventQueue{
		basePath: basePath,
		sequence: time.Now().UnixNano(),
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(basePath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create event queue directory: %w", err)
	}

	return queue, nil
}

// Enqueue adds an event to the queue
func (eq *EventQueue) Enqueue(event *Event) error {
	eq.mu.Lock()
	defer eq.mu.Unlock()

	// Generate unique filename based on timestamp and sequence
	eq.sequence++
	filename := fmt.Sprintf("%d-%d.json", time.Now().UnixNano(), eq.sequence)
	filePath := filepath.Join(eq.basePath, filename)

	event.Timestamp = time.Now()
	if event.ID == "" {
		event.ID = filename[:len(filename)-5] // Remove .json
	}

	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("failed to marshal event: %w", err)
	}

	if err := os.WriteFile(filePath, data, 0644); err != nil {
		return fmt.Errorf("failed to write event: %w", err)
	}

	return nil
}

// Dequeue retrieves and removes the oldest event from the queue
func (eq *EventQueue) Dequeue() (*Event, error) {
	eq.mu.Lock()
	defer eq.mu.Unlock()

	files, err := os.ReadDir(eq.basePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read queue directory: %w", err)
	}

	if len(files) == 0 {
		return nil, nil // Queue is empty
	}

	// Get oldest file (files are sorted by name which includes timestamp)
	oldestFile := files[0]
	filePath := filepath.Join(eq.basePath, oldestFile.Name())

	// Read event
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read event: %w", err)
	}

	var event Event
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, fmt.Errorf("failed to unmarshal event: %w", err)
	}

	// Delete file
	if err := os.Remove(filePath); err != nil {
		return nil, fmt.Errorf("failed to remove event file: %w", err)
	}

	return &event, nil
}

// Peek retrieves the oldest event without removing it
func (eq *EventQueue) Peek() (*Event, error) {
	eq.mu.RLock()
	defer eq.mu.RUnlock()

	files, err := os.ReadDir(eq.basePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read queue directory: %w", err)
	}

	if len(files) == 0 {
		return nil, nil // Queue is empty
	}

	// Get oldest file
	oldestFile := files[0]
	filePath := filepath.Join(eq.basePath, oldestFile.Name())

	// Read event
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read event: %w", err)
	}

	var event Event
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, fmt.Errorf("failed to unmarshal event: %w", err)
	}

	return &event, nil
}

// Size returns the number of events in the queue
func (eq *EventQueue) Size() (int, error) {
	eq.mu.RLock()
	defer eq.mu.RUnlock()

	files, err := os.ReadDir(eq.basePath)
	if err != nil {
		return 0, fmt.Errorf("failed to read queue directory: %w", err)
	}

	return len(files), nil
}

// Clear removes all events from the queue
func (eq *EventQueue) Clear() error {
	eq.mu.Lock()
	defer eq.mu.Unlock()

	files, err := os.ReadDir(eq.basePath)
	if err != nil {
		return fmt.Errorf("failed to read queue directory: %w", err)
	}

	for _, file := range files {
		filePath := filepath.Join(eq.basePath, file.Name())
		if err := os.Remove(filePath); err != nil {
			return fmt.Errorf("failed to remove event file: %w", err)
		}
	}

	return nil
}

