#!/bin/sh
set -eu
case "${1:-all}" in ''|all) modes='plain tls' ;; plain|tls) modes=$1 ;; *) printf 'usage: sh scripts/test_redis_cache_server.sh [all|plain|tls] [all|scheduler]\n' >&2; exit 2 ;; esac
case "${2:-all}" in all) suites='cache rate_limit lease scheduler' ;; scheduler) suites=scheduler ;; *) printf 'suite must be all or scheduler\n' >&2; exit 2 ;; esac
if [ "$#" -gt 2 ]; then printf 'unexpected Redis fixture arguments\n' >&2; exit 2; fi
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
owned_dir=$(mktemp -d)
nonce=${owned_dir##*.}
plain=kranbelk-redis-cache-plain-$nonce
tls=kranbelk-redis-cache-tls-$nonce
cleanup() { docker rm -f -v "$plain" "$tls" >/dev/null 2>&1 || :; rm -rf "$owned_dir"; }
trap cleanup EXIT HUP INT TERM
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$owned_dir/ca.key" -out "$owned_dir/ca.crt" -days 1 -subj '/CN=Kranbelk disposable Redis test CA' >"$owned_dir/cert.log" 2>&1
openssl req -newkey rsa:2048 -nodes -keyout "$owned_dir/server.key" -out "$owned_dir/server.csr" -subj '/CN=Kranbelk disposable Redis server' >>"$owned_dir/cert.log" 2>&1
printf 'subjectAltName=IP:127.0.0.1\nextendedKeyUsage=serverAuth\n' > "$owned_dir/server.ext"
openssl x509 -req -in "$owned_dir/server.csr" -CA "$owned_dir/ca.crt" -CAkey "$owned_dir/ca.key" -CAcreateserial -out "$owned_dir/server.crt" -days 1 -extfile "$owned_dir/server.ext" >>"$owned_dir/cert.log" 2>&1
run_case() (
  label=$1; uri=$2; insecure=$3; ca=$4; action=$5; expected=$6
  if [ -n "$ca" ]; then
    # Add the fixture CA while keeping the system certificates available to Go.
    if [ -n "${SSL_CERT_FILE:-}" ]; then
      cat "$SSL_CERT_FILE" "$ca" > "$owned_dir/combined-ca.pem"
      ca="$owned_dir/combined-ca.pem"
    fi
    export SSL_CERT_FILE="$ca"
  fi
  for suite in $suites; do
    script="$project_dir/scripts/test_redis_${suite}.sh"
    if [ "$suite" = scheduler ]; then script="$project_dir/scripts/test_scheduler_lease_cli.sh"; fi
    if ! KRANBELK_REDIS_URL="$uri" KRANBELK_REDIS_ALLOW_INSECURE="$insecure" KRANBELK_REDIS_EXPECT_ERROR="$expected" KRANBELK_RACE=1 GIN_MODE=release sh "$script" "$action" >"$owned_dir/$label-$suite.log" 2>&1; then
      cat "$owned_dir/$label-$suite.log" >&2; return 1
    fi
    cat "$owned_dir/$label-$suite.log"
  done
)
for mode in $modes; do
  if [ "$mode" = plain ]; then
    name=$plain
    docker run --rm -d --name "$name" --label kranbelk-test=redis-cache -p 127.0.0.1::6379 redis:7-alpine redis-server --save '' --appendonly no --requirepass fixture-server-password >/dev/null
  else
    name=$tls
    docker create --name "$name" --label kranbelk-test=redis-cache -p 127.0.0.1::6379 redis:7-alpine sh -ec '
      mkdir -m 700 /tmp/kranbelk-certs
      mv /tmp/server.crt /tmp/server.key /tmp/ca.crt /tmp/kranbelk-certs/
      chown -R redis:redis /tmp/kranbelk-certs
      exec docker-entrypoint.sh redis-server --save "" --appendonly no \
        --requirepass fixture-server-password --port 0 --tls-port 6379 \
        --tls-cert-file /tmp/kranbelk-certs/server.crt \
        --tls-key-file /tmp/kranbelk-certs/server.key \
        --tls-ca-cert-file /tmp/kranbelk-certs/ca.crt --tls-auth-clients no
    ' >/dev/null
    docker cp "$owned_dir/server.crt" "$name:/tmp/server.crt" >/dev/null
    docker cp "$owned_dir/server.key" "$name:/tmp/server.key" >/dev/null
    docker cp "$owned_dir/ca.crt" "$name:/tmp/ca.crt" >/dev/null
    docker start "$name" >/dev/null
  fi
  attempt=0
  while [ "$attempt" -lt 30 ]; do
    if [ "$(docker inspect -f '{{.State.Running}}' "$name")" != true ]; then docker logs "$name" >&2; exit 1; fi
    if [ "$mode" = plain ]; then
      if docker exec "$name" redis-cli -a fixture-server-password --no-auth-warning ping 2>/dev/null | grep -q '^PONG$'; then break; fi
    else
      if docker exec "$name" redis-cli --tls --cacert /tmp/kranbelk-certs/ca.crt -h 127.0.0.1 -a fixture-server-password --no-auth-warning ping 2>/dev/null | grep -q '^PONG$'; then break; fi
    fi
    attempt=$((attempt+1)); sleep 1
  done
  if [ "$attempt" -eq 30 ]; then docker logs "$name" >&2; printf 'Redis fixture startup timed out\n' >&2; exit 1; fi
  mapping=$(docker port "$name" 6379/tcp)
  port=${mapping##*:}
  case "$port" in ''|*[!0-9]*) printf 'Redis fixture has no valid published port\n' >&2; exit 1 ;; esac
  if [ "$mode" = plain ]; then
    run_case plain "redis://:fixture-server-password@127.0.0.1:$port/0" 1 '' '' ''
  else
    run_case tls "rediss://:fixture-server-password@127.0.0.1:$port/0" 0 "$owned_dir/ca.crt" '' ''
    run_case untrusted "rediss://:fixture-server-password@127.0.0.1:$port/0" 0 '' refuse certificate
    run_case hostname "rediss://:fixture-server-password@localhost:$port/0" 0 "$owned_dir/ca.crt" refuse certificate
  fi
  printf '%s Redis %s verification passed\n' "$mode" "$suites"
  docker stop "$name" >/dev/null
done
