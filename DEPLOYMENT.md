# Deployment Guide

## Development Setup

### Prerequisites
- Go 1.21 or higher
- Git

### Quick Start

1. **Clone the repository**
```bash
git clone https://github.com/yourusername/collaborative_doc_QUIC.git
cd collaborative_doc_QUIC
```

2. **Install dependencies**
```bash
go mod download
```

3. **Run the server**
```bash
go run cmd/server/main.go
```

The server will start:
- HTTP REST API on `http://localhost:8080`
- QUIC Collaboration on `quic://localhost:4433`

### Testing the API

**Create a document**:
```bash
curl -X POST http://localhost:8080/api/documents \
  -H "Content-Type: application/json" \
  -d '{"title":"Test Doc","content":"Hello World"}'
```

**List documents**:
```bash
curl http://localhost:8080/api/documents
```

---

## Production Deployment

### Option 1: Docker Deployment

#### Build Docker Image
```dockerfile
# Dockerfile
FROM golang:1.21-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o server cmd/server/main.go

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/

COPY --from=builder /app/server .

EXPOSE 8080 4433/udp

CMD ["./server"]
```

#### Build and Run
```bash
docker build -t collab-doc-quic .
docker run -p 8080:8080 -p 4433:4433/udp collab-doc-quic
```

---

### Option 2: Kubernetes Deployment

#### Deployment YAML
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: collab-doc-quic
spec:
  replicas: 3
  selector:
    matchLabels:
      app: collab-doc-quic
  template:
    metadata:
      labels:
        app: collab-doc-quic
    spec:
      containers:
      - name: server
        image: collab-doc-quic:latest
        ports:
        - containerPort: 8080
          name: http
        - containerPort: 4433
          protocol: UDP
          name: quic
        resources:
          requests:
            memory: "256Mi"
            cpu: "250m"
          limits:
            memory: "512Mi"
            cpu: "500m"
        livenessProbe:
          httpGet:
            path: /health
            port: 8080
          initialDelaySeconds: 10
          periodSeconds: 30
        readinessProbe:
          httpGet:
            path: /health
            port: 8080
          initialDelaySeconds: 5
          periodSeconds: 10
---
apiVersion: v1
kind: Service
metadata:
  name: collab-doc-quic
spec:
  type: LoadBalancer
  selector:
    app: collab-doc-quic
  ports:
  - name: http
    port: 80
    targetPort: 8080
  - name: quic
    port: 4433
    targetPort: 4433
    protocol: UDP
```

#### Deploy
```bash
kubectl apply -f deployment.yaml
```

---

### Option 3: Systemd Service (Linux)

#### Create Service File
```ini
# /etc/systemd/system/collab-doc-quic.service
[Unit]
Description=Collaborative Document QUIC Server
After=network.target

[Service]
Type=simple
User=www-data
WorkingDirectory=/opt/collab-doc-quic
ExecStart=/opt/collab-doc-quic/server
Restart=on-failure
RestartSec=10

[Install]
WantedBy=multi-user.target
```

#### Deploy
```bash
# Build the binary
go build -o server cmd/server/main.go

# Copy to deployment directory
sudo mkdir -p /opt/collab-doc-quic
sudo cp server /opt/collab-doc-quic/

# Enable and start service
sudo systemctl enable collab-doc-quic
sudo systemctl start collab-doc-quic
sudo systemctl status collab-doc-quic
```

---

## Environment Configuration

### Environment Variables

```bash
# Server Configuration
export HTTP_PORT=8080
export QUIC_PORT=4433

# Database (for production)
export DB_HOST=localhost
export DB_PORT=5432
export DB_NAME=collab_docs
export DB_USER=postgres
export DB_PASSWORD=secret

# Redis (for distributed sessions)
export REDIS_HOST=localhost
export REDIS_PORT=6379

# TLS Certificates (production)
export TLS_CERT_FILE=/path/to/cert.pem
export TLS_KEY_FILE=/path/to/key.pem

# Performance Tuning
export MAX_CLIENTS_PER_DOC=100
export OPERATION_QUEUE_SIZE=1000
export SESSION_CLEANUP_INTERVAL=60s
```

---

## Monitoring Setup

### Prometheus Metrics

Add to `cmd/server/main.go`:
```go
import "github.com/prometheus/client_golang/prometheus/promhttp"

// Add metrics endpoint
router.Handle("/metrics", promhttp.Handler())
```

### Grafana Dashboard

Import the provided dashboard:
```bash
# dashboards/grafana-dashboard.json
```

---

## Performance Tuning

### OS-Level Tuning (Linux)

```bash
# Increase UDP buffer sizes
sudo sysctl -w net.core.rmem_max=2500000
sudo sysctl -w net.core.wmem_max=2500000

# Increase file descriptor limit
ulimit -n 65536

# Make permanent
echo "net.core.rmem_max=2500000" | sudo tee -a /etc/sysctl.conf
echo "net.core.wmem_max=2500000" | sudo tee -a /etc/sysctl.conf
```

### Application Tuning

```go
// Increase GOMAXPROCS for multi-core systems
runtime.GOMAXPROCS(runtime.NumCPU())

// Tune QUIC config
&quic.Config{
    MaxIdleTimeout:  time.Minute * 5,
    KeepAlivePeriod: time.Second * 30,
    EnableDatagrams: true,
    MaxIncomingStreams: 1000,
    MaxIncomingUniStreams: 1000,
}
```

---

## Security Hardening

### Production TLS Certificates

```bash
# Using Let's Encrypt
certbot certonly --standalone -d yourdomain.com

# Update server to use real certificates
export TLS_CERT_FILE=/etc/letsencrypt/live/yourdomain.com/fullchain.pem
export TLS_KEY_FILE=/etc/letsencrypt/live/yourdomain.com/privkey.pem
```

### Firewall Rules

```bash
# Allow HTTP and QUIC
sudo ufw allow 8080/tcp
sudo ufw allow 4433/udp
sudo ufw enable
```

---

## Backup and Recovery

### Document Backup (if using database)

```bash
# PostgreSQL backup
pg_dump -U postgres collab_docs > backup.sql

# Restore
psql -U postgres collab_docs < backup.sql
```

---

## Troubleshooting

### Check Server Status
```bash
curl http://localhost:8080/health
```

### View Logs
```bash
# Systemd
sudo journalctl -u collab-doc-quic -f

# Docker
docker logs -f <container-id>

# Kubernetes
kubectl logs -f deployment/collab-doc-quic
```

### Common Issues

**QUIC connection fails**:
- Check UDP port 4433 is open
- Verify firewall rules
- Check TLS certificate validity

**High latency**:
- Check network conditions
- Monitor CPU/memory usage
- Review operation queue depth

**Memory leaks**:
- Enable session cleanup
- Monitor goroutine count
- Check for unclosed connections

