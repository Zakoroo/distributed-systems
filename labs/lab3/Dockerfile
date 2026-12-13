# Chord node image. Build from labs/lab3:
#   docker build -t chord-node .
# Run with host networking so the node binds to the machine's own IP:
#   docker run -it --rm --network host chord-node -a <ip> -p 4170

ARG GO_VERSION=1.27
ARG ALPINE_VERSION=3.22

# Build stage: compile a static binary. The Makefile's -race build needs cgo,
# so the image uses a plain build instead.
FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/main .

# Runtime stage: a small image with a shell for debugging.
FROM alpine:${ALPINE_VERSION}
# The node keeps uploads in .node-tmp next to its executable, so the
# non-root user owns /app.
RUN adduser -D -h /app chord
WORKDIR /app
COPY --from=build /out/main /app/main
# Sample files for StoreFile, e.g. "StoreFile samples/pg-grimm.txt".
COPY .sample_files /app/samples
USER chord
ENTRYPOINT ["/app/main"]
