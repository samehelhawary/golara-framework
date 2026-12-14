# Golara built against a checkout of the framework, passed as the
# "framework" build context: see run.sh build.
FROM golang:1.27 AS build
COPY --from=framework . /framework
RUN cd /framework && go install ./cmd/golara
WORKDIR /src
RUN golara new bench --module=example.com/bench --framework /framework
WORKDIR /src/bench
COPY _files/ ./
COPY bench.sh /bench.sh
RUN sh /bench.sh

FROM alpine:3
COPY --from=build /src/bench /app
COPY --from=build /out/server /app/server
WORKDIR /app
CMD ["./server", "serve", "--host=0.0.0.0", "--port=8000"]
