# syntax=docker/dockerfile:1

FROM golang:1.25-alpine AS builder

WORKDIR /src

COPY go.work go.work.sum go.mod go.sum ./
COPY validation/go.mod validation/go.sum ./validation/
RUN go mod download

COPY validation/ ./validation/
COPY backend/ ./backend/
COPY Schemas/ ./Schemas/

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/buildbid-server ./backend/cmd/server

FROM alpine:3.21

RUN apk add --no-cache ca-certificates \
  && addgroup -S appgroup \
  && adduser -S appuser -G appgroup

WORKDIR /app

COPY --from=builder /out/buildbid-server /app/buildbid-server
COPY --from=builder /src/Schemas /app/Schemas

RUN mkdir -p /app/uploads && chown -R appuser:appgroup /app

USER appuser

EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=5s --start-period=15s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/health >/dev/null 2>&1 || exit 1

CMD ["/app/buildbid-server"]
