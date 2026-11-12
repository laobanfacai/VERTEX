# Build the static frontend and embed it in the Go server binary.
FROM node:24-bookworm-slim AS web-build
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build:static

FROM golang:1.27-bookworm AS backend-build
WORKDIR /src
COPY go.mod go.sum ./
COPY . .
COPY --from=web-build /src/web/out /src/server/webui/dist
RUN CGO_ENABLED=0 go build -tags embedui -trimpath -ldflags="-s -w" -o /out/wsartex ./cmd/wsartex

FROM python:3.12-slim-bookworm AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl wget git jq dnsutils whois nmap \
    && rm -rf /var/lib/apt/lists/* \
    && pip install --no-cache-dir python-docx pdfplumber pypdf \
    && useradd --create-home --uid 10001 wsartex
WORKDIR /app
COPY --from=backend-build /out/wsartex /app/wsartex
COPY skills/ /app/skills/
RUN mkdir -p /app/data && chown -R wsartex:wsartex /app
USER wsartex
VOLUME ["/app/data"]
EXPOSE 8787
ENTRYPOINT ["/app/wsartex"]
CMD ["-addr", ":8787", "-data", "/app/data", "-proxy", "127.0.0.1:8788"]
