# Golara: a new application from the starter, with the bench routes.
# Build from a published version (GOLARA_VERSION) or, with
# checkout.Dockerfile, from this repository's working tree.
FROM golang:1.27 AS build
ARG GOLARA_VERSION=v1.2.3
RUN go install github.com/samehelhawary/golara-framework/cmd/golara@${GOLARA_VERSION}
WORKDIR /src
RUN golara new bench --module=example.com/bench
WORKDIR /src/bench
COPY _files/ ./
COPY bench.sh /bench.sh
RUN sh /bench.sh

FROM alpine:3
COPY --from=build /src/bench /app
COPY --from=build /out/server /app/server
WORKDIR /app
CMD ["./server", "serve", "--host=0.0.0.0", "--port=8000"]
