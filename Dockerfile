# syntax=docker/dockerfile:1
# Build stage: Go 1.26 (pinned, no "latest") image matching the module's go directive.
FROM golang:1.26 AS builder

ARG TARGETOS=linux
ARG TARGETARCH=amd64

WORKDIR /src

COPY go.mod ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/patrol ./cmd/server

# Runtime stage: minimal image carrying only the binary and config.
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

COPY --from=builder /out/patrol /usr/local/bin/patrol
COPY config.json /etc/hualong/config.json

EXPOSE 51845

ENTRYPOINT ["/usr/local/bin/patrol", "-config", "/etc/hualong/config.json"]
