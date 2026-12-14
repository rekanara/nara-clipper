# Cross-compile on the build host: arm64 images need no QEMU for Go.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG VERSION= TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags "-s -w -X github.com/rekanara/nara-clipper/be/internal/system/interface/http.Version=${VERSION}" -o /out/api ./cmd/api

# Alpine instead of distroless: `api backup|restore` and the automatic backup
# before `api migrate` shell out to pg_dump/pg_restore/psql (17 reads 16 and 17).
FROM alpine:3.25
RUN apk upgrade --no-cache && apk add --no-cache postgresql17-client ca-certificates tzdata \
    && adduser -D -H -u 65532 nonroot && install -d -o 65532 -g 65532 -m 700 /backups
COPY --from=build /out/api /api
USER 65532
EXPOSE 3000
HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=3 CMD ["/api", "healthcheck"]
ENTRYPOINT ["/api"]
