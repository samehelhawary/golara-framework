# syntax=docker/dockerfile:1
# The development image of "golara dock": Go, the golara tool, Node.js
# for frontend assets and the database clients. The application's source is mounted at /app, so the
# image is built once and reused while you work.
FROM golang:1.27-bookworm

ARG UID=1000
ARG GID=1000
ARG GOLARA_VERSION=latest

# The PostgreSQL client comes from the PostgreSQL project, in the version
# of the pgsql service: the one of Debian is older, and its pg_dump
# refuses a newer server, which "golara schema:dump" needs.
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl \
 && install -d /usr/share/postgresql-common/pgdg \
 && curl -fsSL -o /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc https://www.postgresql.org/media/keys/ACCC4CF8.asc \
 && echo "deb [signed-by=/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc] https://apt.postgresql.org/pub/repos/apt bookworm-pgdg main" > /etc/apt/sources.list.d/pgdg.list \
 && apt-get update \
 && apt-get install -y --no-install-recommends postgresql-client-17 default-mysql-client redis-tools \
 && rm -rf /var/lib/apt/lists/*

# Node.js and npm, for the assets of the auth stacks ("golara dock npm").
COPY --from=node:24-bookworm-slim /usr/local/bin/node /usr/local/bin/node
COPY --from=node:24-bookworm-slim /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx

# A user with the host's ids, so files the container writes into the
# mounted application belong to you on Linux.
RUN groupadd -o -g "$GID" golara \
 && useradd -o -m -u "$UID" -g "$GID" -s /bin/bash golara \
 && mkdir -p /home/golara/.cache/go-build \
 && chown -R "$UID:$GID" /go /home/golara

USER golara
ENV GOCACHE=/home/golara/.cache/go-build
RUN go install github.com/samehelhawary/golara-framework/cmd/golara@"$GOLARA_VERSION"

WORKDIR /app
EXPOSE 8000 5173
CMD ["golara", "serve", "./cmd/app", "--watch", "--", "serve", "--host=0.0.0.0"]
