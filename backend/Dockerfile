# syntax=docker/dockerfile:1

# ---- build ------------------------------------------------------------------
FROM golang:1.26-alpine AS build
WORKDIR /src
RUN apk add --no-cache ca-certificates tzdata
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/bootstrap ./cmd/bootstrap
RUN mkdir -p /out/data/recordings

# ---- runtime ----------------------------------------------------------------
# Alpine (not distroless): the meeting recorder mixes audio with ffmpeg (libopus).
FROM alpine:3.21
RUN apk add --no-cache ffmpeg ca-certificates tzdata \
 && addgroup -S -g 65532 nonroot && adduser -S -D -H -u 65532 -G nonroot nonroot
COPY --from=build /out/api /app/api
COPY --from=build /out/migrate /app/migrate
COPY --from=build /out/bootstrap /app/bootstrap
# Dev recording directory (LOCAL_RECORDING_PATH=/app/data/recordings), owned by the
# runtime user; deploy/dev bind-mounts D:/MeetingApplication/Recordings here.
# uat and prod store recordings in S3 and mount nothing.
COPY --from=build --chown=65532:65532 /out/data /app/data
USER 65532:65532
EXPOSE 8080
# The binary probes /readyz itself (no curl needed).
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 CMD ["/app/api", "-healthcheck"]
ENTRYPOINT ["/app/api"]
