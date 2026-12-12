FROM golang:1.26.12-bookworm AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ledger ./cmd/ledger

FROM node:24.14.0-bookworm-slim AS frontend
COPY --from=backend /usr/local/go /usr/local/go
COPY --from=backend /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
ENV PATH="/usr/local/go/bin:${PATH}"
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/go.mod web/go.sum ./
RUN go mod download
COPY web/ ./
RUN npm run build

FROM alpine:3.24.4
RUN mkdir /data && chown 10001:10001 /data && chmod 700 /data
COPY --from=backend /out/ledger /usr/local/bin/ledger
COPY --from=frontend /web/dist/ /ui/
USER 10001:10001
WORKDIR /data
EXPOSE 8420
STOPSIGNAL SIGINT
HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8420/api/v1/health"]
ENTRYPOINT ["/usr/local/bin/ledger"]
CMD ["serve", "--addr", "0.0.0.0:8420", "--vault", "/data/ledger.db", "--static-dir", "/ui"]
