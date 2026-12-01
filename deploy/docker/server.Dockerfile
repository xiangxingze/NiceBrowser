FROM golang:1.23-bookworm AS builder

WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN go build -o /out/nicebrowser-server ./cmd/server

FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=builder /out/nicebrowser-server /usr/local/bin/nicebrowser-server

EXPOSE 8080

CMD ["nicebrowser-server"]
