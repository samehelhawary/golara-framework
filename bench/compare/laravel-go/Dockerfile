# Laravel Go: a minimal application (app/) with the framework's default
# middleware and cookie sessions.
FROM golang:1.27 AS build
WORKDIR /src
COPY app/ ./
RUN go mod download && CGO_ENABLED=0 go build -trimpath -o /out/server . \
 && { printf 'APP_NAME=Laravel\nAPP_ENV=production\nAPP_DEBUG=false\nLOG_CHANNEL=stderr\nLOG_LEVEL=error\n'; \
      printf 'APP_KEY=base64:%s\n' "$(head -c 32 /dev/urandom | base64)"; \
      printf 'APP_URL=http://app:8000\nDATABASE_URL=postgres://bench:bench@postgres:5432/bench?sslmode=disable\n'; \
      printf 'SESSION_DRIVER=cookie\nCACHE_STORE=memory\nQUEUE_CONNECTION=sync\nSERVER_HOST=0.0.0.0\nSERVER_PORT=8000\n'; } > /out/.env

FROM alpine:3
WORKDIR /app
COPY --from=build /out/.env /app/.env
COPY --from=build /out/server /app/server
CMD ["./server", "serve"]
