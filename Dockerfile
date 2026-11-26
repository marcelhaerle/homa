# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:24-alpine AS web-builder
WORKDIR /src/web

RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile

COPY web/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS go-builder
WORKDIR /src

ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=0.1.0-dev

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist

RUN mkdir -p /data && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/homa ./cmd/homa

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /

COPY --from=go-builder /out/homa /homa
COPY --from=go-builder --chown=65532:65532 /data /data

ENV HOMA_ADDR=:8080 \
    HOMA_DB_PATH=/data/homa.db

EXPOSE 8080
VOLUME ["/data"]

ENTRYPOINT ["/homa"]
