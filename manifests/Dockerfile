# =============================================================================
# QUACK Service - Multi-stage Dockerfile
# =============================================================================
FROM golang:1.26-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o quack-service .

# =============================================================================
FROM alpine:3.19

RUN apk add --no-cache ca-certificates
COPY --from=builder /app/quack-service /usr/local/bin/quack-service

# Non-root. The numeric id matches runAsUser in manifests/quack-service.yaml.
USER 65532:65532
EXPOSE 8080 8081
ENTRYPOINT ["/usr/local/bin/quack-service"]
