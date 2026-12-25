# Every base image is pinned to a digest, so a build cannot change by itself.
# Dependabot moves the tag and the digest together (.github/dependabot.yml).

# 1. The web app.
FROM node:26.13.0-trixie-slim@sha256:5adad64f9a1fca2d51972caa65983634c8a774eb300d72b20f7f2a0f60368072 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/ ./
RUN npm run build

# 2. The server, with the web app inside it.
FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
# The commit being built. The build context has no .git to read it from.
# GET /api/health reports it.
ARG REVISION=""
RUN mkdir -p /out/data \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -tags webdist -trimpath -ldflags="-s -w -X main.revision=${REVISION}" \
    -o /out/shopcom ./cmd/shopcom

# 3. What runs: root certificates, time zones and the server. No shell, no packages.
FROM gcr.io/distroless/static-debian13:latest@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a
ARG REVISION=""
# The source label links the published package to the repository.
LABEL org.opencontainers.image.title="Shopcom" \
      org.opencontainers.image.description="Remembers what to buy, and works out where to order it for the least" \
      org.opencontainers.image.source="https://github.com/Marcowich0/Shopcom" \
      org.opencontainers.image.revision="${REVISION}"
COPY --from=build /out/shopcom /usr/local/bin/shopcom
# The only folder this user can write to. A new named volume takes over its owner.
COPY --from=build --chown=99:100 /out/data/ /data/
# nobody:users on Unraid.
USER 99:100
EXPOSE 8080
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --start-interval=1s --retries=3 \
  CMD ["/usr/local/bin/shopcom", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/shopcom"]
