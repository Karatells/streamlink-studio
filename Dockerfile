# docker build -t streamlink-studio .
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev COMMIT=
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
COPY plugins ./plugins
COPY web ./web
RUN P=github.com/Karatells/streamlink-studio/internal/version && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X $P.Version=$VERSION -X $P.Commit=$COMMIT" -o /out/streamlink-studio ./cmd/streamlink-studio

FROM python:3.13-alpine3.23
RUN apk add --no-cache ffmpeg su-exec tini tzdata && pip install --no-cache-dir --root-user-action=ignore streamlink
COPY --from=build /out/streamlink-studio /usr/local/bin/
COPY docker/entrypoint.sh /usr/local/bin/docker-entrypoint
# STUDIO_DOCKER: the panel does not replace itself, a new version is a new image
ENV STUDIO_DOCKER=1 STUDIO_DATA=/data STUDIO_ADDR=:8080 HOME=/tmp
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --start-interval=2s \
  CMD wget -q -O /dev/null "http://127.0.0.1:${STUDIO_ADDR##*:}/healthz" || exit 1
ENTRYPOINT ["tini", "--", "docker-entrypoint"]
CMD ["streamlink-studio"]
