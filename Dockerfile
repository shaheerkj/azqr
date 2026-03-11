# Dockerfile for Azure Quick Review
# Multi-stage build: compiles Go binary, then packages into a minimal image.

# ── Stage 1: Build ──────────────────────────────────────────────
FROM golang:1.26-alpine AS builder
RUN apk add --no-cache git
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=0.0.0-dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags "-s -w -X github.com/Azure/azqr/cmd/azqr/commands.version=${VERSION}" \
    -o /out/azqr ./cmd/azqr/main.go

# ── Stage 2: Runtime ────────────────────────────────────────────
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/azqr /usr/local/bin/azqr

# Expose HTTP port for MCP server and viewer
EXPOSE 8080

# Override CMD at runtime:
#   docker run <image>                            → MCP server (default)
#   docker run <image> serve -p 8080 --open=false → Web viewer
ENTRYPOINT ["/usr/local/bin/azqr"]
CMD ["mcp", "--mode", "http", "--addr", ":8080"]