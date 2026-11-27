ARG NODE_IMAGE=node:22.23.4-bookworm-slim@sha256:5ec23b7c622b00547753bc6ffd78085dd868a68aeb41c8e0a1418f033e13d96d
ARG GO_IMAGE=golang:1.26.10-bookworm@sha256:5de7c99eb78ca5e515a4c340235d0955ec5964a5071c492c15503d7c267da473
FROM ${NODE_IMAGE} AS frontend
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/index.html web/tsconfig.json web/vite.config.ts ./
COPY web/src ./src
RUN npm run build

FROM ${GO_IMAGE} AS builder
WORKDIR /src
ARG GOPROXY=https://proxy.golang.org,direct
ARG VERSION=dev
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
COPY docs/business.schema.json ./docs/business.schema.json
COPY web/embed.go ./web/embed.go
COPY web/src/contracts.ts ./web/src/contracts.ts
COPY --from=frontend /src/web/dist ./web/dist
RUN go run ./cmd/contracts -check && go build -trimpath -buildvcs=false -ldflags="-s -w -X main.version=${VERSION}" -o /out/prismgate ./cmd/prismgate

FROM scratch AS runtime
ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.title="PrismGate" \
      org.opencontainers.image.source="https://github.com/halfisnine/prism-gate" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/prismgate /app/prismgate
USER 10001:10001
ENV GOMAXPROCS=1 GOMEMLIMIT=96MiB
EXPOSE 8080
WORKDIR /config
STOPSIGNAL SIGTERM
ENTRYPOINT ["/app/prismgate"]
CMD ["serve", "--config", "/config/config.yaml"]
HEALTHCHECK --interval=30s --timeout=3s --retries=3 CMD ["/app/prismgate", "healthcheck", "--config", "/config/config.yaml"]
