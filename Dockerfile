ARG GO_VERSION=1.27

FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend
WORKDIR /src

ADD --checksum=sha256:f8973e42576d29b82d0b580d31af154670b3069debca658d9a73f2ff528ab160 \
    https://codeload.github.com/dullage/flatnotes/tar.gz/refs/tags/v5.5.5 \
    /tmp/flatnotes.tar.gz

RUN tar -xzf /tmp/flatnotes.tar.gz --strip-components=1 -C /src

RUN --mount=type=cache,target=/root/.npm \
    npm ci && npm run build && test -s client/dist/index.html

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS backend
WORKDIR /src

ARG TARGETOS
ARG TARGETARCH

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -mod=readonly -trimpath -o /snotes ./cmd/snotes

FROM alpine:3.23
WORKDIR /app

RUN addgroup -S -g 1000 snotes \
    && adduser -S -D -H -u 1000 -G snotes snotes \
    && mkdir -p /data/attachments \
    && chown -R snotes:snotes /data

COPY --from=backend /snotes /usr/local/bin/snotes
COPY --from=frontend /src/client/dist/ /app/client/dist/
COPY --from=frontend /src/LICENSE /usr/share/licenses/flatnotes-frontend/LICENSE

ENV FLATNOTES_HOST=0.0.0.0 \
    FLATNOTES_PORT=8080 \
    FLATNOTES_PATH=/data \
    FLATNOTES_WEB_DIR=/app/client/dist \
    FLATNOTES_AUTH_TYPE=totp

USER 1000:1000
VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=15s --retries=3 \
    CMD wget -q -O /dev/null "http://127.0.0.1:${FLATNOTES_PORT}${FLATNOTES_PATH_PREFIX:-}/health" || exit 1

ENTRYPOINT ["/usr/local/bin/snotes"]