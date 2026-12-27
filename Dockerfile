# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
#
# mailrat-web on distroless, for linux/amd64 and linux/arm64. See docs/docker.md.
# The build stages run on the build machine and cross-compile, so no emulation
# is needed. Base images are pinned by digest; update tag and digest together.

FROM --platform=$BUILDPLATFORM node:26.14.0-alpine@sha256:454d0b047f8c94058fee4e5c4c05c6ff84eb61989321c334cbb6f343f295a9eb AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/mailrat-web/ cmd/mailrat-web/
COPY internal/ internal/
COPY --from=web /src/internal/web/dist/ internal/web/dist/
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/mailrat-web ./cmd/mailrat-web \
    && mkdir /out/data

# static has CA certificates, time zone data, /tmp and no shell.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG VERSION=dev
ARG REVISION=unknown
ARG CREATED
LABEL org.opencontainers.image.title="mailrat" \
      org.opencontainers.image.description="Self-hosted Gmail client with a web UI" \
      org.opencontainers.image.source="https://github.com/rsubr/mailrat" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.base.name="gcr.io/distroless/static-debian13:nonroot" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$REVISION" \
      org.opencontainers.image.created="$CREATED"
COPY --from=build /out/mailrat-web /mailrat-web
# A new named volume copies this directory's owner.
COPY --from=build --chown=65532:65532 /out/data /data
# The container network is the boundary: publish no port beyond the TLS proxy.
ENV MAILRAT_ADDR=0.0.0.0:9000 \
    MAILRAT_LISTEN_ANY=1 \
    MAILRAT_HIDE_LINK=1 \
    MAILRAT_DATA_DIR=/data
USER 65532:65532
VOLUME ["/data"]
EXPOSE 9000
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 CMD ["/mailrat-web", "health"]
ENTRYPOINT ["/mailrat-web"]
