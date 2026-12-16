# syntax=docker/dockerfile:1
# Production image: static Go binary with the embedded web bundle on a
# non-root scratch base. No shell, compiler, or package manager ships in
# the final stage (docs/SECURITY_ARCHITECTURE.md section 10). `make build`
# verifies this with tools/imagecheck.

FROM node:24.22.1-bookworm-slim@sha256:55fb5f5a527ea2c5c4a95f963e48ef90aa38c7b346054fdc8ee9957a2b55d205 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26.12-bookworm@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff AS go
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
COPY --from=web /src/internal/platform/webui/dist/app/ internal/platform/webui/dist/app/
RUN go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /out/qali ./cmd/qali
RUN mkdir -p /out/blobs

# Go uses this PEM bundle for outbound TLS. Update the notice with each pin.
ADD --checksum=sha256:e356a5219f234da64b8589947e3a6f1ed9fc0906358c8d354d804bf3c0ff2f12 https://curl.se/ca/cacert-2026-12-03.pem /out/roots.crt
RUN chmod 0644 /out/roots.crt

FROM scratch
COPY --from=go /out/roots.crt /etc/ssl/certs/ca-certificates.crt
COPY LICENSE deploy/runtime/CA-NOTICE /usr/share/doc/qali/
COPY --from=go /out/qali /usr/local/bin/qali
COPY --from=go --chown=65532:65532 /out/blobs /var/lib/qali/blobs
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/qali"]
