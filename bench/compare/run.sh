#!/usr/bin/env bash
# Runs the framework comparison: see README.md.
#
#   ./run.sh build [stack...]   build the images (all stacks by default)
#   ./run.sh setup              start PostgreSQL and load the posts table
#   ./run.sh <stack...>         benchmark stacks, appending to results.tsv
#   ./run.sh teardown           remove the containers and the network
#
# Stacks: golara golara-mw laravel-go goravel goravel-pool laravel-octane
# laravel-fpm laravel-fpm-persistent.
#
# Environment: ROUNDS (3), DURATION (20s), CONNS (64), THREADS (6),
# ENDPOINTS ("/hello /api/posts /page"), the cpusets SERVER_CPUS (2-5),
# DB_CPUS (6-9) and WRK_CPUS (10-15), GOLARA=checkout to build Golara
# from this repository instead of GOLARA_VERSION (v1.2.3).
set -euo pipefail
cd "$(dirname "$0")"

ROUNDS=${ROUNDS:-3} DURATION=${DURATION:-20s} CONNS=${CONNS:-64} THREADS=${THREADS:-6}
ENDPOINTS=${ENDPOINTS:-"/hello /api/posts /page"}
SERVER_CPUS=${SERVER_CPUS:-2-5} DB_CPUS=${DB_CPUS:-6-9} WRK_CPUS=${WRK_CPUS:-10-15}
NET=benchcmp
ALL="golara golara-mw laravel-go goravel goravel-pool laravel-octane laravel-fpm laravel-fpm-persistent"

image() { # the image a stack runs
  case $1 in
  golara | golara-mw) echo benchcmp-golara ;;
  laravel-fpm | laravel-fpm-persistent) echo benchcmp-laravel-fpm ;;
  *) echo "benchcmp-$1" ;;
  esac
}

build() {
  [ $# -gt 0 ] || set -- $ALL
  docker build -q -t benchcmp-wrk wrk >/dev/null
  for s in "$@"; do
    echo "building $s"
    case $s in
    golara | golara-mw)
      if [ "${GOLARA:-}" = checkout ]; then
        docker build -q -t benchcmp-golara -f golara/checkout.Dockerfile --build-context framework=../.. golara
      else
        docker build -q -t benchcmp-golara --build-arg GOLARA_VERSION="${GOLARA_VERSION:-v1.2.3}" golara
      fi ;;
    laravel-go) docker build -q -t benchcmp-laravel-go laravel-go ;;
    goravel) docker build -q -t benchcmp-goravel goravel ;;
    goravel-pool) docker build -q -t benchcmp-goravel-pool --build-arg POOL=25 goravel ;;
    laravel-octane) docker build -q -t benchcmp-laravel-octane --target octane laravel ;;
    laravel-fpm | laravel-fpm-persistent)
      docker build -q -t benchcmp-laravel-fpm --target fpm laravel
      docker build -q -t benchcmp-nginx -f laravel/nginx.Dockerfile laravel ;;
    *) echo "unknown stack $s" >&2; exit 2 ;;
    esac >/dev/null
  done
}

setup() {
  docker network inspect $NET >/dev/null 2>&1 || docker network create $NET >/dev/null
  docker rm -f benchcmp-postgres >/dev/null 2>&1 || true
  docker run -d --name benchcmp-postgres --network $NET --network-alias postgres --cpuset-cpus="$DB_CPUS" \
    -e POSTGRES_USER=bench -e POSTGRES_PASSWORD=bench -e POSTGRES_DB=bench \
    postgres:17-alpine -c max_connections=300 -c shared_buffers=256MB >/dev/null
  for _ in $(seq 1 60); do
    docker exec benchcmp-postgres pg_isready -U bench -q 2>/dev/null && break
    sleep 1
  done
  sleep 2
  docker exec -i benchcmp-postgres psql -q -U bench bench <seed.sql
  echo "postgres ready with $(docker exec benchcmp-postgres psql -U bench bench -tAc 'select count(*) from posts') posts"
}

stop() { docker rm -f benchcmp-app benchcmp-fpm >/dev/null 2>&1 || true; }

teardown() {
  stop
  docker rm -f benchcmp-postgres >/dev/null 2>&1 || true
  docker network rm $NET >/dev/null 2>&1 || true
}

client() { docker run --rm --network $NET --cpuset-cpus="$WRK_CPUS" benchcmp-wrk "$@"; }

start() {
  local app="--name benchcmp-app --network $NET --network-alias app --cpuset-cpus=$SERVER_CPUS"
  case $1 in
  golara) docker run -d $app --env-file bench.env benchcmp-golara ;;
  golara-mw) docker run -d $app --env-file bench.env -e BENCH_MIDDLEWARE=1 benchcmp-golara ;;
  laravel-go | goravel | goravel-pool) docker run -d $app "$(image "$1")" ;;
  laravel-octane) docker run -d $app --env-file bench.env -e OCTANE_WORKERS="${OCTANE_WORKERS:-8}" benchcmp-laravel-octane ;;
  laravel-fpm | laravel-fpm-persistent)
    local persistent=
    [ "$1" = laravel-fpm-persistent ] && persistent=1
    docker run -d --name benchcmp-fpm --network $NET --network-alias fpm --cpuset-cpus="$SERVER_CPUS" --env-file bench.env \
      -e FPM_CHILDREN="${FPM_CHILDREN:-16}" -e DB_PERSISTENT=$persistent benchcmp-laravel-fpm
    docker run -d $app benchcmp-nginx ;;
  esac >/dev/null
}

memory() { # the server's memory: process RSS for Go servers, the containers' for PHP
  case $1 in
  laravel-octane | laravel-fpm*)
    for c in benchcmp-app benchcmp-fpm; do
      docker stats --no-stream --format '{{.MemUsage}}' $c 2>/dev/null || true
    done | awk '{print $1}' | paste -sd+ - ;;
  *) docker exec benchcmp-app grep VmRSS /proc/1/status | awk '{printf "%.0fMiB\n", $2/1024}' ;;
  esac
}

bench() {
  local s=$1
  stop
  start "$s"
  for _ in $(seq 1 90); do
    [ "$(client curl -s -o /dev/null -w '%{http_code}' http://app:8000/hello)" = 200 ] && break
    sleep 1
  done
  for ep in $ENDPOINTS; do
    echo "check $s $ep: $(client curl -s -o /dev/null -w '%{http_code}, %{size_download} bytes' http://app:8000$ep)"
  done
  for ep in $ENDPOINTS; do
    client wrk -t"$THREADS" -c"$CONNS" -d10s http://app:8000$ep >/dev/null
    for r in $(seq 1 "$ROUNDS"); do
      local out rps p99 errors
      out=$(client wrk -t"$THREADS" -c"$CONNS" -d"$DURATION" --latency http://app:8000$ep)
      rps=$(awk '/Requests\/sec/ {print $2}' <<<"$out")
      p99=$(awk '$1 == "99%" {print $2}' <<<"$out")
      errors=$(awk '/Non-2xx|Socket errors/' <<<"$out" | tr -s ' \n' ' ')
      printf '%s\t%s\t%s\t%s\t%s\n' "$s" "$ep" "$rps" "$p99" "${errors:-ok}" | tee -a results.tsv
    done
  done
  client wrk -t"$THREADS" -c"$CONNS" -d15s http://app:8000/page >/dev/null &
  sleep 10
  printf '%s\tmemory\t%s\n' "$s" "$(memory "$s")" | tee -a results.tsv
  wait
  stop
}

case ${1:-} in
build) shift; build "$@" ;;
setup) setup ;;
teardown) teardown ;;
"" | -h | --help) sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//' ;;
*) for s in "$@"; do bench "$s"; done ;;
esac
