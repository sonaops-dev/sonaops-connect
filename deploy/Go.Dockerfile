# syntax=docker/dockerfile:1
FROM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY db ./db
COPY internal ./internal
ARG SERVICE
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/sonaops "./cmd/$SERVICE"

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 10001 sonaops \
    && adduser -S -D -H -u 10001 -G sonaops sonaops
COPY --from=build /out/sonaops /usr/local/bin/sonaops
COPY deploy/go-entrypoint.sh /usr/local/bin/go-entrypoint
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/go-entrypoint"]
CMD ["sonaops"]
