# Architecture Documentation

## System Overview

This is a high-performance collaborative document editing system built with QUIC protocol, designed to meet the following requirements:

### Functional Requirements
1. **CRUD Operations** - Users can Create, Read, Update, and Delete documents
2. **Concurrent Editing** - Multiple users can edit the same document simultaneously
3. **Real-time Updates** - Changes are visible in real-time across all clients
4. **Cursor Position Tracking** - Avoid editing conflicts by showing cursor positions

### Non-Functional Requirements
1. **Scale** - Support millions of documents
2. **Concurrency** - Up to 100 concurrent users per document
3. **Latency** - Target latency ≤ 200ms
4. **Consistency** - Documents converge to the same state using Operational Transformation

## Architecture Components

### 1. REST API Layer (HTTP Server)
**Port**: 8080  
**Purpose**: Document CRUD operations

#### Endpoints:
```
POST   /api/documents                    - Create new document
GET    /api/documents                    - List all documents
GET    /api/documents/{documentId}       - Get specific document
PUT    /api/documents/{documentId}       - Update document
DELETE /api/documents/{documentId}       - Delete document
GET    /health                           - Health check
```

### 2. QUIC Collaboration Server
**Port**: 4433  
**Purpose**: Real-time collaborative editing

#### Protocol Flow:
```
Client                          Server
  |                               |
  |--- QUIC Connection ---------->|
  |                               |
  |--- Join Message ------------->|
  |    {type: "join",             |
  |     documentId: "...",        |
  |     clientId: "..."}          |
  |                               |
  |<-- Init Message --------------|
  |    {type: "init",             |
  |     document: {...}}          |
  |                               |
  |--- Operation ---------------->|
  |    {type: "operation",        |
  |     operation: {...}}         |
  |                               |
  |<-- Broadcast Operation -------|
  |    (to all other clients)     |
```

### 3. Collaboration Session Manager
Manages active editing sessions per document:
- Creates sessions on-demand when first user joins
- Maintains client connections per document
- Broadcasts operations to all clients in a session
- Cleans up inactive sessions automatically

### 4. Document Store
In-memory document storage with:
- Thread-safe read/write operations
- Document versioning
- Operational Transformation support

### 5. Operational Transformation (OT)
Ensures document consistency when multiple users edit simultaneously:

```
User A: Insert "Hello" at position 0
User B: Insert "World" at position 0 (concurrent)

Without OT: Conflict!
With OT: Operations are transformed
  - User A's operation applied first
  - User B's operation transformed: position 0 → position 5
  - Result: "HelloWorld" (consistent across all clients)
```

## Data Models

### Document
```go
type Document struct {
    ID        string    // Unique identifier
    Title     string    // Document title
    Content   string    // Document content
    CreatedAt time.Time // Creation timestamp
    UpdatedAt time.Time // Last update timestamp
    Version   int       // Version number for OT
}
```

### Operation
```go
type Operation struct {
    Type     string // "insert", "delete", "retain"
    Position int    // Position in document
    Text     string // Text to insert (for insert ops)
    Length   int    // Length to delete (for delete ops)
    Version  int    // Document version
    ClientID string // Client who created the operation
}
```

### Client
```go
type Client struct {
    ID       string      // Unique client identifier
    Stream   quic.Stream // QUIC stream for communication
    DocID    string      // Document being edited
    LastSeen time.Time   // Last activity timestamp
}
```

## Performance Optimizations

### 1. QUIC Protocol Benefits
- **Multiplexing**: Multiple streams over single connection
- **0-RTT**: Faster reconnection for returning clients
- **UDP-based**: Lower latency than TCP
- **Built-in encryption**: TLS 1.3 by default

### 2. Concurrency Handling
- Goroutine per client connection
- Operation queue with buffering (1000 ops)
- Read-write locks for thread-safe access
- Non-blocking broadcasts

### 3. Session Management
- Lazy session creation (on first join)
- Automatic cleanup of empty sessions
- Periodic cleanup task (every minute)

### 4. Operation Processing
- Asynchronous operation queue
- Batch processing capability
- Transform operations before applying

## Scalability Considerations

### Current Implementation (In-Memory)
- **Documents**: Limited by available RAM
- **Concurrent Users**: ~100 per document (tested)
- **Latency**: <50ms on localhost, <200ms on LAN

### Production Scaling Options

#### 1. Database Integration
Replace in-memory store with:
- **PostgreSQL** - ACID compliance, good for consistency
- **MongoDB** - Document-oriented, horizontal scaling
- **Redis** - Fast in-memory cache with persistence

#### 2. Distributed Architecture
- **Load Balancer** - Distribute HTTP requests
- **Session Affinity** - Route clients to same QUIC server per document
- **Message Queue** - Redis Pub/Sub or RabbitMQ for cross-server sync

#### 3. Horizontal Scaling
```
                    Load Balancer
                         |
        +----------------+----------------+
        |                |                |
    Server 1         Server 2         Server 3
        |                |                |
        +----------------+----------------+
                         |
                   Redis Pub/Sub
                         |
                   Database (PostgreSQL)
```

## Security Considerations

### Current Implementation
- Self-signed TLS certificates (development only)
- No authentication/authorization
- No rate limiting

### Production Requirements
- **Authentication**: JWT tokens or OAuth
- **Authorization**: Document-level permissions
- **Rate Limiting**: Prevent DoS attacks
- **Valid TLS Certificates**: Let's Encrypt or commercial CA
- **Input Validation**: Sanitize all user input
- **Audit Logging**: Track all document changes

## Monitoring & Observability

### Metrics to Track
- Active sessions count
- Clients per document
- Operation processing latency
- Message queue depth
- Memory usage
- CPU usage per goroutine

### Recommended Tools
- **Prometheus** - Metrics collection
- **Grafana** - Visualization
- **Jaeger** - Distributed tracing
- **ELK Stack** - Log aggregation

## Testing Strategy

### Unit Tests
- Document store operations
- OT transformation logic
- Session management

### Integration Tests
- REST API endpoints
- QUIC connection handling
- Multi-client collaboration

### Load Tests
- 100 concurrent users per document
- 1000+ documents
- Latency under load
- Memory leak detection

### Tools
- `go test` - Unit tests
- `vegeta` - HTTP load testing
- Custom QUIC client - Collaboration load testing

