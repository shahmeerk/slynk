# syntax=docker/dockerfile:1
# Slynk panel: a single static Go binary in an otherwise empty image.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X slynk/internal/app.Version=${VERSION}" -o /out/slynk ./cmd/slynk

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
