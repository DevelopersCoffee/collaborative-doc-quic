package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"collaborative-doc-quic/internal/models"
	"collaborative-doc-quic/internal/storage"
)

type DocumentHandler struct {
	store      *models.DocumentStore
	metadataDB *storage.MetadataDB
	objectStore *storage.ObjectStore
}

func NewDocumentHandler(store *models.DocumentStore, metadataDB *storage.MetadataDB, objectStore *storage.ObjectStore) *DocumentHandler {
	return &DocumentHandler{
		store:       store,
		metadataDB:  metadataDB,
		objectStore: objectStore,
	}
}

// CreateDocument handles POST /api/documents
func (h *DocumentHandler) CreateDocument(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	doc := &models.Document{
		ID:      uuid.New().String(),
		Title:   req.Title,
		Content: req.Content,
		Version: 1,
	}

	// Save to in-memory store
	if err := h.store.Create(doc); err != nil {
		http.Error(w, "Failed to create document", http.StatusInternalServerError)
		return
	}

	// Save to persistent storage
	now := time.Now()
	metadata := &storage.DocumentMetadata{
		ID:        doc.ID,
		Title:     doc.Title,
		CreatedAt: now,
		UpdatedAt: now,
		Version:   doc.Version,
		Size:      int64(len(doc.Content)),
		EditCount: 0,
		Edits:     make([]*models.Operation, 0),
	}
	if err := h.metadataDB.SaveMetadata(metadata); err != nil {
		http.Error(w, "Failed to save document metadata", http.StatusInternalServerError)
		return
	}

	if err := h.objectStore.SaveObject(doc.ID, doc.Content); err != nil {
		http.Error(w, "Failed to save document content", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(doc)
}

// GetDocument handles GET /api/documents/{documentId}
func (h *DocumentHandler) GetDocument(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	docID := vars["documentId"]

	doc, exists := h.store.Get(docID)
	if !exists {
		http.Error(w, "Document not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(doc)
}

// UpdateDocument handles PUT /api/documents/{documentId}
func (h *DocumentHandler) UpdateDocument(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	docID := vars["documentId"]

	var req struct {
		Content string `json:"content"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	doc, err := h.store.Update(docID, req.Content)
	if err != nil {
		http.Error(w, "Failed to update document", http.StatusInternalServerError)
		return
	}
	if doc == nil {
		http.Error(w, "Document not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(doc)
}

// DeleteDocument handles DELETE /api/documents/{documentId}
func (h *DocumentHandler) DeleteDocument(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	docID := vars["documentId"]

	if !h.store.Delete(docID) {
		http.Error(w, "Document not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ListDocuments handles GET /api/documents
func (h *DocumentHandler) ListDocuments(w http.ResponseWriter, r *http.Request) {
	// Load from persistent storage
	metadataList, err := h.metadataDB.ListAll()
	if err != nil {
		http.Error(w, "Failed to list documents", http.StatusInternalServerError)
		return
	}

	// Convert to document list
	docs := make([]*models.Document, 0, len(metadataList))
	for _, metadata := range metadataList {
		// Load content from object store
		content, err := h.objectStore.LoadObject(metadata.ID)
		if err != nil {
			http.Error(w, "Failed to load document content", http.StatusInternalServerError)
			return
		}

		doc := &models.Document{
			ID:      metadata.ID,
			Title:   metadata.Title,
			Content: content,
			Version: metadata.Version,
		}
		docs = append(docs, doc)

		// Update in-memory store
		if _, exists := h.store.Get(doc.ID); !exists {
			h.store.Create(doc)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(docs)
}

