# syntax=docker/dockerfile:1
#
# One image, three units. cmd/khabavar dispatches on KH_ROLE (ADR-DB-002), so identity, api
# and worker are the same binary with a different role — building three images would let them
# drift, which is the failure the single-binary rule exists to prevent.
#
# Layout: the api container also serves the four built apps through nginx, because the Go
# binary has no static handler (the apps are separate origins on purpose and each needs a
# history fallback for its router). nginx listens on 8080-8083, the API on 8099.

# The registry prefix is an ARG because Docker Hub is not reachable from every network this
# project is built on (it answers 403 RBAC from the Iranian side). The default is the canonical
# name; a mirror is a build flag, not a code change:
#   podman build --build-arg REGISTRY=docker.arvancloud.ir/library/ -t khabavar:local .
ARG REGISTRY=docker.io/library/

# ── stage 1: the four apps ────────────────────────────────────────────────────────────────
FROM ${REGISTRY}node:22-alpine AS web
WORKDIR /src/web
# The API origin is baked in at build time (VITE_API_BASE). Behind a reverse proxy serving
# /api/v1 on the same host, the default is already correct; a split deployment overrides it.
ARG VITE_API_BASE=/api/v1
ENV VITE_API_BASE=$VITE_API_BASE
COPY web/package.json web/package-lock.json ./
COPY web/shared/package.json shared/
COPY web/main/package.json main/
COPY web/shop/package.json shop/
COPY web/admin/package.json admin/
COPY web/magazine/package.json magazine/
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN for app in main shop admin magazine; do npm run build --workspace "$app"; done

# ── stage 2: the binary ───────────────────────────────────────────────────────────────────
# go.mod declares go 1.26.0 and the project builds with 1.27.1 in the dev container; pinning
# 1.25 here failed at `go mod download` with "go.mod requires go >= 1.26.0".
FROM ${REGISTRY}golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# CGO_ENABLED=0: a static binary, so the runtime stage needs no libc and no build tools.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/khabavar ./cmd/khabavar

# ── stage 3: runtime ─────────────────────────────────────────────────────────────────────
FROM ${REGISTRY}alpine:3.20
RUN apk add --no-cache ca-certificates nginx tzdata \
 && mkdir -p /srv/apps /var/lib/khabavar/media /run/nginx \
 && chown -R nginx:nginx /var/lib/khabavar/media /run/nginx /srv/apps

COPY --from=build /out/khabavar /usr/local/bin/khabavar
COPY --from=web /src/web/main/dist     /srv/apps/main
COPY --from=web /src/web/shop/dist     /srv/apps/shop
COPY --from=web /src/web/admin/dist    /srv/apps/admin
COPY --from=web /src/web/magazine/dist /srv/apps/magazine
COPY deploy/nginx.conf /etc/nginx/nginx.conf
COPY deploy/nginx-api.conf /etc/nginx/api.conf
COPY deploy/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/entrypoint.sh

# Media uploads land here (KH_STORAGE_ADAPTER=local). Mount a volume on it, or point the
# storage adapter at S3 — the adapter is config, not code (architecture rule 6).
VOLUME ["/var/lib/khabavar/media"]

EXPOSE 8099 8080 8081 8082 8083
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
