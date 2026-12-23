# syntax=docker/dockerfile:1
#
# One image for the whole app. Build stages run on the builder architecture
# and the Go binary is cross-compiled. The final stage is the target
# architecture so it carries CA certificates for HTTPS issuers.
#
#   docker build -f deploy/docker/Dockerfile -t ghcr.io/izmno/assemble:dev . # pragma: allowlist secret

FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable && corepack prepare pnpm@10.33.4 --activate
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build && rm -f dist/mockServiceWorker.js

FROM --platform=$BUILDPLATFORM golang:1.27.5 AS build
WORKDIR /src
ARG TARGETOS
ARG TARGETARCH
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN rm -rf services/gateway/internal/webui/assets
COPY --from=web /src/dist services/gateway/internal/webui/assets
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w" -o /out/assemble ./cmd/assemble

# base (not static) so the image has CA certificates for the HTTPS issuer.
FROM gcr.io/distroless/base-debian12:nonroot
ARG ASSEMBLE_VERSION=dev
ENV ASSEMBLE_VERSION=$ASSEMBLE_VERSION
COPY --from=build /out/assemble /assemble
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/assemble"]
CMD ["all"]
