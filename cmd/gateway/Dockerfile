FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build

WORKDIR /build

COPY go.mod go.sum ./

RUN go mod download

COPY . .

ARG TARGETOS
ARG TARGETARCH

RUN --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    CGO_ENABLED=0 \
    GOOS=$TARGETOS \
    GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false -o /out/$TARGETARCH/gateway ./cmd/gateway


# Certificates are the same everywhere too, and without a RUN in the last stage no other CPU has to be emulated.
FROM --platform=$BUILDPLATFORM alpine AS certs

RUN apk add --no-cache ca-certificates


FROM alpine

ARG TARGETARCH

COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
# The Docker workflow compiles with a cache and hands its binaries over as the build stage.
COPY --from=build /out/$TARGETARCH/gateway /bin/gateway

# Which build this is, see internal/version.
ARG VERSION=dev
ARG COMMIT=unknown
ENV KITTYBOT_VERSION=$VERSION KITTYBOT_COMMIT=$COMMIT

ENTRYPOINT ["/bin/gateway"]

CMD ["-config", "/var/lib/gateway/config.toml"]
