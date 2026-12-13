FROM golang:1.26-alpine AS builder

ENV GOCACHE=/root/.cache/go-build

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked \
    --mount=type=cache,target=/var/lib/apk,sharing=locked \
    apk add --no-cache \
        --repository="https://dl-cdn.alpinelinux.org/alpine/edge/main" \
        --repository="https://dl-cdn.alpinelinux.org/alpine/edge/community" \
        "build-base" \
        "libheif-dev>=1.21"

WORKDIR /app

RUN --mount=type=cache,target=/go/pkg/mod \
    go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0

COPY go.mod go.sum ./

RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

RUN sqlc generate

RUN --mount=type=cache,target="/root/.cache/go-build" \
    CGO_ENABLED=1 go build \
        -ldflags="-s -w" \
        -o govd ./cmd/main.go

FROM alpine:3.22 AS runtime

WORKDIR /app

RUN --mount=type=cache,target=/var/cache/apk,sharing=locked \
    --mount=type=cache,target=/var/lib/apk,sharing=locked \
    apk add --no-cache \
        --repository="https://dl-cdn.alpinelinux.org/alpine/edge/main" \
        --repository="https://dl-cdn.alpinelinux.org/alpine/edge/community" \
        "ffmpeg>=8.0" \
        "libheif>=1.21" \
        "python3" \
        "py3-brotli" \
        "py3-certifi" \
        "py3-mutagen" \
        "py3-pycryptodomex" \
        "py3-requests" \
        "py3-websockets" \
        "deno"

# yt-dlp from pip rather than apk: youtube breaks it often and the
# fixes land on pypi weeks before alpine. [default] pulls yt-dlp-ejs,
# which together with deno solves youtube's javascript challenges;
# the compiled dependencies come from apk above (system site packages)
# so nothing has to be built against musl here.
# bump YTDLP_REFRESH (any value) to force a fresh yt-dlp on rebuild,
# otherwise buildkit happily reuses the cached layer.
ARG YTDLP_REFRESH=0
RUN python3 -m venv --system-site-packages /opt/yt-dlp \
    && /opt/yt-dlp/bin/pip install --no-cache-dir --upgrade "yt-dlp[default]" \
    && ln -s /opt/yt-dlp/bin/yt-dlp /usr/local/bin/yt-dlp \
    && yt-dlp --version

COPY --from=builder /app/govd ./govd

ENTRYPOINT ["./govd"]