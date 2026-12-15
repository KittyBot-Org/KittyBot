FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build

WORKDIR /build

COPY go.mod go.sum ./

RUN go mod download

COPY . .

ARG TARGETOS
ARG TARGETARCH

RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 \
    GOOS=$TARGETOS \
    GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false -o gateway ./cmd/gateway


# Certificates are the same everywhere too, and without a RUN in the last stage no other CPU has to be emulated.
FROM --platform=$BUILDPLATFORM alpine AS certs

RUN apk add --no-cache ca-certificates


FROM alpine

COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /build/gateway /bin/gateway

# Which build this is, see internal/version.
ARG VERSION=dev
ARG COMMIT=unknown
ENV KITTYBOT_VERSION=$VERSION KITTYBOT_COMMIT=$COMMIT

ENTRYPOINT ["/bin/gateway"]

CMD ["-config", "/var/lib/gateway/config.toml"]
