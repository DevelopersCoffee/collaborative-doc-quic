package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"html/template"
	"io"
	"log"
	"math/big"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/quic-go/quic-go"
	"collaborative-doc-quic/internal/collaboration"
	"collaborative-doc-quic/internal/handlers"
	"collaborative-doc-quic/internal/models"
	"collaborative-doc-quic/internal/names"
	"collaborative-doc-quic/internal/storage"
)

const (
	quicAddr = "0.0.0.0:4433"
	httpAddr = "0.0.0.0:8080"
)

var (
	templates    *template.Template
	hubManager   *collaboration.WebSocketHubManager
	docStore     *models.DocumentStore
	metadataDB   *storage.MetadataDB
	objectStore  *storage.ObjectStore
	eventQueue   *storage.EventQueue
	upgrader = websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			return true
		},
	}
)

func main() {
	// Load templates
	var err error
	templates, err = template.ParseGlob("templates/*.html")
	if err != nil {
		log.Fatal("Failed to load templates:", err)
	}

	// Initialize storage layer
	var err2 error
	metadataDB, err2 = storage.NewMetadataDB("./data/metadata")
	if err2 != nil {
		log.Fatal("Failed to create metadata DB:", err2)
	}

	objectStore, err2 = storage.NewObjectStore("./data/objects")
	if err2 != nil {
		log.Fatal("Failed to create object store:", err2)
	}

	eventQueue, err2 = storage.NewEventQueue("./data/events")
	if err2 != nil {
		log.Fatal("Failed to create event queue:", err2)
	}

	// Initialize stores and managers
	docStore = models.NewDocumentStore()
	sessionManager := collaboration.NewSessionManager(docStore)
	hubManager = collaboration.NewWebSocketHubManager(docStore)
	docHandler := handlers.NewDocumentHandler(docStore, metadataDB, objectStore)

	// Start compaction worker
	compactionWorker := storage.NewCompactionWorker(metadataDB, objectStore, eventQueue, docStore, 30*time.Second)
	go compactionWorker.Start()
	log.Println("Compaction worker started (30s interval)")

	// Start HTTP REST API server with WebSocket support
	go startHTTPServer(docHandler, metadataDB, eventQueue)

	// Start QUIC collaboration server
	startQUICServer(sessionManager, docStore, metadataDB, eventQueue)
}

func startHTTPServer(docHandler *handlers.DocumentHandler, metadataDB *storage.MetadataDB, eventQueue *storage.EventQueue) {
	router := mux.NewRouter()

	// Web UI routes
	router.HandleFunc("/", documentsPageHandler).Methods("GET")
	router.HandleFunc("/editor/{id}", editorPageHandler).Methods("GET")
	router.HandleFunc("/ws/{id}", websocketHandler).Methods("GET")

	// Document CRUD endpoints
	router.HandleFunc("/api/documents", docHandler.CreateDocument).Methods("POST")
	router.HandleFunc("/api/documents", docHandler.ListDocuments).Methods("GET")
	router.HandleFunc("/api/documents/{documentId}", docHandler.GetDocument).Methods("GET")
	router.HandleFunc("/api/documents/{documentId}", docHandler.UpdateDocument).Methods("PUT")
	router.HandleFunc("/api/documents/{documentId}", docHandler.DeleteDocument).Methods("DELETE")

	// Health check
	router.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "healthy"})
	}).Methods("GET")

	log.Printf("HTTP REST API server listening on %s", httpAddr)
	if err := http.ListenAndServe(httpAddr, router); err != nil {
		log.Fatalf("HTTP server error: %v", err)
	}
}

func startQUICServer(sessionManager *collaboration.SessionManager, docStore *models.DocumentStore, metadataDB *storage.MetadataDB, eventQueue *storage.EventQueue) {
	tlsConfig := generateTLSConfig()

	listener, err := quic.ListenAddr(quicAddr, tlsConfig, &quic.Config{
		MaxIdleTimeout:  time.Minute * 5,
		KeepAlivePeriod: time.Second * 30,
		EnableDatagrams: true,
	})
	if err != nil {
		log.Fatalf("Failed to start QUIC listener: %v", err)
	}
	defer listener.Close()

	log.Printf("QUIC collaboration server listening on %s", quicAddr)

	// Cleanup inactive sessions periodically
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			sessionManager.CleanupInactiveSessions()
		}
	}()

	for {
		conn, err := listener.Accept(context.Background())
		if err != nil {
			log.Printf("Error accepting connection: %v", err)
			continue
		}

		go handleConnection(conn, sessionManager, docStore, metadataDB, eventQueue)
	}
}

func handleConnection(conn quic.Connection, sessionManager *collaboration.SessionManager, docStore *models.DocumentStore, metadataDB *storage.MetadataDB, eventQueue *storage.EventQueue) {
	defer conn.CloseWithError(0, "connection closed")

	for {
		stream, err := conn.AcceptStream(context.Background())
		if err != nil {
			log.Printf("Error accepting stream: %v", err)
			return
		}

		go handleStream(stream, sessionManager, docStore, metadataDB, eventQueue)
	}
}

func handleStream(stream quic.Stream, sessionManager *collaboration.SessionManager, docStore *models.DocumentStore, metadataDB *storage.MetadataDB, eventQueue *storage.EventQueue) {
	defer stream.Close()

	// Read initial message to get document ID
	buf := make([]byte, 4096)
	n, err := stream.Read(buf)
	if err != nil {
		log.Printf("Error reading from stream: %v", err)
		return
	}

	var initMsg struct {
		Type       string `json:"type"`
		DocumentID string `json:"documentId"`
		ClientID   string `json:"clientId"`
	}

	if err := json.Unmarshal(buf[:n], &initMsg); err != nil {
		log.Printf("Error parsing init message: %v", err)
		return
	}

	if initMsg.Type != "join" {
		log.Printf("Invalid init message type: %s", initMsg.Type)
		return
	}

	// Verify document exists
	if _, exists := docStore.Get(initMsg.DocumentID); !exists {
		stream.Write([]byte(`{"type":"error","message":"Document not found"}`))
		return
	}

	// Generate client ID if not provided
	clientID := initMsg.ClientID
	if clientID == "" {
		clientID = uuid.New().String()
	}

	// Get or create collaboration session
	session := sessionManager.GetOrCreateSession(initMsg.DocumentID)
	session.AddClient(clientID, stream)
	defer session.RemoveClient(clientID)

	// Handle incoming operations
	for {
		n, err := stream.Read(buf)
		if err != nil {
			if err != io.EOF {
				log.Printf("Error reading from stream: %v", err)
			}
			return
		}

		var msg struct {
			Type      string            `json:"type"`
			Operation *models.Operation `json:"operation"`
		}

		if err := json.Unmarshal(buf[:n], &msg); err != nil {
			log.Printf("Error parsing message: %v", err)
			continue
		}

		if msg.Type == "operation" && msg.Operation != nil {
			msg.Operation.ClientID = clientID
			session.HandleOperation(msg.Operation)

			// Save edit to metadata DB
			if err := metadataDB.AppendEdit(initMsg.DocumentID, msg.Operation); err != nil {
				log.Printf("Warning: failed to append edit: %v", err)
			}

			// Enqueue event
			event := &storage.Event{
				Type: "operation",
				Data: map[string]interface{}{
					"documentId": initMsg.DocumentID,
					"clientId":   clientID,
					"operation":  msg.Operation,
				},
			}
			if err := eventQueue.Enqueue(event); err != nil {
				log.Printf("Warning: failed to enqueue event: %v", err)
			}
		}
	}
}

func generateTLSConfig() *tls.Config {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		log.Fatalf("Failed to generate RSA key: %v", err)
	}

	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(time.Hour * 24 * 365),
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		log.Fatalf("Failed to create certificate: %v", err)
	}

	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		log.Fatalf("Failed to create TLS certificate: %v", err)
	}

	return &tls.Config{
		Certificates: []tls.Certificate{tlsCert},
		NextProtos:   []string{"collaborative-doc-quic"},
	}
}

func documentsPageHandler(w http.ResponseWriter, r *http.Request) {
	if err := templates.ExecuteTemplate(w, "documents.html", nil); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func editorPageHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	data := map[string]string{
		"DocumentID": vars["id"],
	}
	if err := templates.ExecuteTemplate(w, "editor_new.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func websocketHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	docID := vars["id"]

	log.Printf("WebSocket connection request for document %s from %s", docID, r.RemoteAddr)

	// Upgrade to WebSocket
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket upgrade error for document %s: %v", docID, err)
		return
	}
	log.Printf("WebSocket upgraded successfully for document %s", docID)

	// Wait for join message
	var joinMsg struct {
		Type       string `json:"type"`
		ClientID   string `json:"clientId"`
		DocumentID string `json:"documentId"`
	}

	if err := conn.ReadJSON(&joinMsg); err != nil {
		log.Printf("Error reading join message: %v", err)
		conn.Close()
		return
	}

	if joinMsg.Type != "join" || joinMsg.DocumentID != docID {
		log.Printf("Invalid join message")
		conn.Close()
		return
	}

	clientID := joinMsg.ClientID
	log.Printf("Client %s joined document %s via WebSocket", clientID, docID)

	// Get or create hub
	hub := hubManager.GetOrCreateHub(docID)

	// Generate random name for the client
	clientName := names.GenerateRandomName()

	// Create client
	client := &collaboration.WebSocketClient{
		ID:    clientID,
		Name:  clientName,
		DocID: docID,
		Conn:  conn,
		Send:  make(chan []byte, 256),
		Hub:   hub,
	}

	// Try to get document from in-memory store first
	doc, exists := docStore.Get(docID)
	if !exists {
		// Document not in memory, load from persistent storage
		metadata, err := metadataDB.Get(docID)
		if err != nil || metadata == nil {
			log.Printf("Document %s not found in metadata DB: %v", docID, err)
			conn.WriteJSON(map[string]string{
				"type":  "error",
				"error": "Document not found",
			})
			conn.Close()
			return
		}

		// Load content from object store
		content, err := objectStore.LoadObject(docID)
		if err != nil {
			log.Printf("Failed to load content for document %s: %v", docID, err)
			conn.WriteJSON(map[string]string{
				"type":  "error",
				"error": "Failed to load document content",
			})
			conn.Close()
			return
		}

		// Create document object for in-memory store
		doc = &models.Document{
			ID:      metadata.ID,
			Title:   metadata.Title,
			Content: content,
			Version: metadata.Version,
		}

		// Add to in-memory store
		docStore.Create(doc)
		log.Printf("Loaded document %s from disk into memory", docID)
	} else {
		log.Printf("Using existing in-memory document %s (content length: %d)", docID, len(doc.Content))
	}

	// Start write pump goroutine FIRST
	go client.WritePump()

	// Register client (this will trigger BroadcastClientJoin)
	hub.Register <- client

	// Send initial document state using the hub's method (via the send channel)
	log.Printf("Sending init message to client %s for document %s", clientID, docID)
	hub.SendDocumentState(client)
	log.Printf("Init message sent successfully to client %s", clientID)

	// Start reading (this blocks)
	client.ReadPump(metadataDB, eventQueue)
}

