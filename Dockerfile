# syntax=docker/dockerfile:1
# Slynk panel: a single static Go binary in an otherwise empty image.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X slynk/internal/app.Version=${VERSION}" -o /out/slynk ./cmd/slynk

# The virus scanner: the official ClamAV image (Debian flavour: it has Intel and ARM builds) plus this binary, running `slynk scanworker`.
# Build it with --target scanner (docker compose does).
FROM clamav/clamav-debian:stable AS scanner
COPY --from=build /out/slynk /usr/local/bin/slynk
ENTRYPOINT ["/usr/local/bin/slynk", "scanworker"]
HEALTHCHECK --interval=60s --timeout=5s --start-period=30s --retries=3 \
    CMD ["sh", "-c", "test $(( $(date +%s) - $(stat -c %Y /scan/heartbeat) )) -lt 120"]

# The panel: the default target.
FROM scratch
LABEL org.opencontainers.image.title="Slynk" \
      org.opencontainers.image.description="Grab it. Stream it. Stay private." \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.source="https://github.com/OWNER/slynk"
COPY --from=build /out/slynk /slynk
USER 65532:65532
EXPOSE 8443
ENTRYPOINT ["/slynk"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/slynk", "healthcheck"]
