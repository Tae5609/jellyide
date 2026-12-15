FROM golang:alpine AS backend
# buildx sets TARGETARCH per platform for multi-arch builds; without
# buildx it is empty and go falls back to the host architecture.
ARG TARGETARCH
# Release version baked into the binary (main.version); the release
# workflow passes the tag. Plain builds stay "dev" and never self-update.
ARG VERSION=dev
ENV GOARCH=${TARGETARCH}
WORKDIR /app
COPY backend/go.mod .
RUN go mod download
COPY backend/ .
RUN go mod tidy
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags "-s -w -X main.version=${VERSION}" -o server .

FROM node:20-alpine AS frontend
WORKDIR /app
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ .
RUN npm run build

FROM alpine:latest
# The pip yt-dlp stays as the system fallback: with YTDLP_MANAGED on (the
# default) JellyIDE installs and auto-updates its own yt-dlp zipapp under
# <DATA_DIR>/bin, running it with python3 from this line.
RUN apk add --no-cache ffmpeg python3 py3-pip nodejs npm     && pip3 install yt-dlp mutagen --break-system-packages
WORKDIR /app
COPY --from=backend /app/server .
COPY --from=backend /app/update_metadata.py .
COPY --from=frontend /app/build ./frontend/build
ENV PORT=8080
ENV DOWNLOAD_DIR=/mnt/media/music
# App state (SQLite database, managed yt-dlp, SAML keys, installed
# updates). Mount a local-disk volume here; never a network share.
ENV DATA_DIR=/data
VOLUME ["/data"]
ENV CONCURRENT_DOWNLOAD=2
EXPOSE 8080
CMD ["./server"]
