# Quick Start Guide

Get up and running with the QUIC Collaborative Editor in 5 minutes!

## Prerequisites

- Go 1.21 or higher installed
- A modern web browser (Chrome, Firefox, Safari, or Edge)

## Step 1: Clone and Build

```bash
# Clone the repository
git clone https://github.com/DevelopersCoffee/collaborative-doc-quic.git
cd collaborative-doc-quic

# Download dependencies
go mod download

# Build the server
go build -o bin/server cmd/server/main.go
```

## Step 2: Run the Server

```bash
./bin/server
```

You should see output like:
```
2026/01/13 10:00:00 Compaction worker started (30s interval)
2026/01/13 10:00:00 HTTP REST API server listening on 0.0.0.0:8080
2026/01/13 10:00:00 QUIC collaboration server listening on 0.0.0.0:4433
```

## Step 3: Create Your First Document

### Option A: Using the Web UI

1. Open your browser to `http://localhost:8080`
2. You'll see a list of documents (empty at first)
3. Click on any existing document or create a new one via the API

### Option B: Using the API

```bash
curl -X POST http://localhost:8080/api/documents \
  -H "Content-Type: application/json" \
  -d '{"title":"My First Document","content":"Hello QUIC!"}'
```

Response:
```json
{
  "id": "abc-123-def-456",
  "title": "My First Document",
  "content": "Hello QUIC!",
  "version": 1,
  "createdAt": "2026-01-13T10:00:00Z",
  "updatedAt": "2026-01-13T10:00:00Z"
}
```

## Step 4: Open the Editor

Navigate to: `http://localhost:8080/editor/{document-id}`

Replace `{document-id}` with the ID from the previous step.

## Step 5: Test Real-Time Collaboration

1. **Open the same URL in multiple browser tabs**
2. Notice each tab gets a unique session name (e.g., "Happy Eagle", "Clever Penguin")
3. **Start typing in one tab**
4. **Watch the text appear instantly in all other tabs!**

## What You'll See

### Active Users Panel
On the right side, you'll see:
- Your session name with an avatar
- All other connected users with their names
- Total user count

### Metrics Panel
Real-time statistics:
- **Latency**: Round-trip time for operations
- **Operations**: Number of edits processed
- **Version**: Current document version
- **Document ID**: Unique identifier

### Activity Log
A live feed showing:
- When users join/leave
- Document initialization
- Save operations

## Next Steps

### Explore the API

```bash
# List all documents
curl http://localhost:8080/api/documents

# Get a specific document
curl http://localhost:8080/api/documents/{id}

# Update a document
curl -X PUT http://localhost:8080/api/documents/{id} \
  -H "Content-Type: application/json" \
  -d '{"content":"Updated content"}'
```

### Understand the Architecture

Read [ARCHITECTURE.md](ARCHITECTURE.md) to learn about:
- QUIC protocol implementation
- Operational Transformation algorithm
- Event sourcing and compaction
- Storage architecture

### Check the Code

Key files to explore:
- `cmd/server/main.go` - Server entry point
- `internal/collaboration/websocket_hub.go` - Real-time sync logic
- `internal/models/document.go` - Data models and OT implementation
- `internal/storage/` - Persistence layer

## Troubleshooting

### Port Already in Use

If you see "address already in use" errors:

```bash
# Find and kill the process using port 8080
lsof -ti:8080 | xargs kill -9

# Or use a different port by modifying cmd/server/main.go
```

### Browser Can't Connect

1. Check that the server is running
2. Verify you're using `http://` not `https://`
3. Try a different browser
4. Check browser console for errors (F12)

### Changes Not Syncing

1. Check the browser console for WebSocket errors
2. Verify multiple tabs are connected to the same document ID
3. Look at the server logs for error messages

## Performance Tips

### For Development
- The server uses in-memory storage by default
- Data persists to the `data/` directory
- Restart the server to reload from disk

### For Production
- Use a proper database for metadata
- Configure object storage (S3, GCS)
- Set up proper TLS certificates for QUIC
- Enable monitoring and logging

## What's Next?

Now that you have it running, try:

1. **Stress test** - Open 10+ tabs and type simultaneously
2. **Network simulation** - Use browser DevTools to throttle network
3. **Code exploration** - Read through the implementation
4. **Customization** - Add features like rich text, comments, etc.

Happy coding! 🚀

