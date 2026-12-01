FROM golang:1.23-bookworm AS builder

WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN go build -o /out/nicebrowser-agent ./cmd/agent

FROM debian:bookworm-slim

ENV DEBIAN_FRONTEND=noninteractive \
    NB_HEADLESS=false \
    NB_LISTEN_ADDR=0.0.0.0:17890 \
    NB_DATA_DIR=/app/data

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    xvfb \
    x11vnc \
    novnc \
    websockify \
    libdbus-glib-1-2 \
    libgtk-3-0 \
    libasound2 \
    libx11-xcb1 \
    libxcomposite1 \
    libxcursor1 \
    libxdamage1 \
    libxi6 \
    libxtst6 \
    libnss3 \
    libcups2 \
    libxss1 \
    libxrandr2 \
    libgbm1 \
    libdrm2 \
    fonts-liberation \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=builder /out/nicebrowser-agent /usr/local/bin/nicebrowser-agent
RUN mkdir -p /app/data

EXPOSE 17890 6080

CMD ["nicebrowser-agent"]
