# syntax=docker/dockerfile:1

# --- build: static binary, cgo off (modernc.org/sqlite is pure go) ---
FROM golang:1.26-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd cmd
COPY internal internal
COPY static static
# root package: embeds qa-report.md for the /qa page
COPY qareport.go qa-report.md ./

RUN CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags="-s -w" -o /out/quotes ./cmd/quotes

# --- run: minimal alpine, non-root, db under /data (host dropbox bind) ---
FROM alpine:3.21

# uid 1000 matches the host user that owns the dropbox bind mount,
# so sqlite can write quotes.db + its rollback journal there.
RUN adduser -D -u 1000 quotes

ENV QUOTES_DB=/data/quotes.db \
    PORT=8080

COPY --from=build /out/quotes /usr/local/bin/quotes

WORKDIR /data
USER quotes
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
    CMD wget -q -O /dev/null "http://127.0.0.1:${PORT}/healthz" || exit 1

ENTRYPOINT ["quotes"]
