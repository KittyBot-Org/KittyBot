# The website is arch-independent, so build it once on the runner.
FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend

WORKDIR /app

COPY service/backend/frontend/package.json service/backend/frontend/package-lock.json ./

RUN --mount=type=cache,target=/root/.npm \
    npm ci

COPY service/backend/frontend/ ./

RUN npx nuxt generate


FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build

WORKDIR /build

COPY go.mod go.sum ./

RUN go mod download

COPY . .
COPY --from=frontend /app/.output/public ./service/backend/frontend/dist

ARG TARGETOS
ARG TARGETARCH

RUN --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    CGO_ENABLED=0 \
    GOOS=$TARGETOS \
    GOARCH=$TARGETARCH \
    go build -trimpath -o backend ./cmd/backend


FROM alpine

RUN apk add --no-cache ca-certificates

COPY --from=build /build/backend /bin/backend

ENTRYPOINT ["/bin/backend"]

CMD ["-config", "/var/lib/backend/config.toml"]
