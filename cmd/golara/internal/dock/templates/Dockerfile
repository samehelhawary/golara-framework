# syntax=docker/dockerfile:1
# The development image of "golara dock": Go, the golara tool and the
# database clients. The application's source is mounted at /app, so the
# image is built once and reused while you work.
FROM golang:1.27-bookworm

ARG UID=1000
ARG GID=1000
ARG GOLARA_VERSION=latest

RUN apt-get update \
 && apt-get install -y --no-install-recommends postgresql-client default-mysql-client redis-tools \
 && rm -rf /var/lib/apt/lists/*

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
EXPOSE 8000
CMD ["golara", "serve", "./cmd/app", "--watch", "--", "serve", "--host=0.0.0.0"]
