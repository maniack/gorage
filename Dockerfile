# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web ./
# Shared with the Go backend; the SPA imports the JSON from there.
COPY internal/money/currencies.json /src/internal/money/
COPY internal/catalog/catalog.json /src/internal/catalog/
# Shown in the app.
COPY docs/privacy /src/docs/privacy
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web /src/internal/webui/dist ./internal/webui/dist
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/gorage ./cmd/gorage

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/gorage /gorage
EXPOSE 8080 9090
# Numeric, so that runAsNonRoot can verify it (distroless nonroot = 65532).
USER 65532:65532
ENTRYPOINT ["/gorage"]
CMD ["serve"]
