# Goravel: its application skeleton with the bench routes. POOL, when set,
# sets the pool's idle and open connections (the skeleton keeps 10 idle
# and opens up to 100).
FROM golang:1.27 AS build
ARG GORAVEL_VERSION=v1.18.1
ARG POOL=
RUN git clone -q --depth 1 --branch ${GORAVEL_VERSION} https://github.com/goravel/goravel /src/app \
 && rm -rf /src/app/.git /src/app/app/http/controllers/user_controller.go
WORKDIR /src/app
COPY _files/ ./
RUN if [ -n "$POOL" ]; then \
      sed -i -e "s/\"max_idle_conns\": 10,/\"max_idle_conns\": $POOL,/" -e "s/\"max_open_conns\": 100,/\"max_open_conns\": $POOL,/" config/database.go \
      && grep -q "\"max_open_conns\": $POOL," config/database.go; \
    fi \
 && { printf 'APP_NAME=Goravel\nAPP_ENV=production\nAPP_DEBUG=false\nLOG_CHANNEL=stack\nLOG_LEVEL=error\n'; \
      printf 'APP_KEY=%s\n' "$(head -c 48 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 32)"; \
      printf 'SESSION_DRIVER=file\nAPP_URL=http://localhost\nAPP_HOST=0.0.0.0\nAPP_PORT=8000\n'; \
      printf 'DB_CONNECTION=postgres\nDB_HOST=postgres\nDB_PORT=5432\nDB_DATABASE=bench\nDB_USERNAME=bench\nDB_PASSWORD=bench\n'; } > .env \
 && grep -q '^APP_KEY=.\{32\}$' .env \
 && go mod download && CGO_ENABLED=0 go build -trimpath -o /out/server .

FROM alpine:3
COPY --from=build /src/app /app
COPY --from=build /out/server /app/server
WORKDIR /app
RUN mkdir -p storage/framework/sessions storage/logs
CMD ["./server"]
