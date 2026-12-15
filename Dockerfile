# Go services: api, worker, bot, migrate (one image, pick the binary with `command`).
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=
ENV CGO_ENABLED=0
RUN for cmd in api worker bot migrate; do \
      go build -trimpath \
        -ldflags="-s -w -X github.com/MikioNatsu/tensei_v2/internal/platform/buildinfo.Version=${VERSION} -X github.com/MikioNatsu/tensei_v2/internal/platform/buildinfo.Commit=${COMMIT}" \
        -o /out/tensei-$cmd ./cmd/$cmd; \
    done

FROM alpine:3.22
# ffmpeg/ffprobe: the worker transcodes uploaded episodes to HLS.
RUN apk add --no-cache ca-certificates ffmpeg && adduser -S -H app \
    && mkdir -p /data/media && chown app /data/media
COPY --from=build /out/ /usr/local/bin/
USER app
EXPOSE 8080
CMD ["tensei-api"]
