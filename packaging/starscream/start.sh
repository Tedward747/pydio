#!/usr/bin/env bash
set -Eeuo pipefail

unset CELLS_MINIO_ALLOW_CROSSMOUNT
db_pid=
cells_pid=
cleanup() {
    trap '' TERM INT
    if [[ -n "$cells_pid" ]]; then
        kill -TERM "$cells_pid" 2>/dev/null || :
        wait "$cells_pid" || :
    fi
    if [[ -n "$db_pid" ]]; then
        kill -TERM "$db_pid" 2>/dev/null || :
        wait "$db_pid" || :
    fi
}
trap cleanup EXIT
trap 'exit 0' TERM INT

# Only change ownership on application-owned directories, never recursively.
install -d -o 99 -g 100 /var/cells
if ! gosu 99:100 test -w /archive || ! gosu 99:100 test -w /archive/pydio; then
    echo "UID 99 (Unraid nobody) must be able to write /archive and /archive/pydio. Check existing Unraid permissions; do not run a recursive reset." >&2
    exit 1
fi

docker-entrypoint.sh mariadbd --bind-address=127.0.0.1 \
    --character-set-server=utf8mb4 --collation-server=utf8mb4_bin &
unset CELLS_MINIO_ALLOW_CROSSMOUNT
db_pid=$!
for ((n=0; n<120; n++)); do
    if ! kill -0 "$db_pid" 2>/dev/null; then
        echo "MariaDB exited before it was ready." >&2
        exit 1
    fi
    # Official init runs with --skip-networking. Do not accept that temporary server.
    if mariadb-admin --protocol=TCP -h 127.0.0.1 --connect-timeout=2 ping >/dev/null 2>&1 \
        && healthcheck.sh --connect --innodb_initialized >/dev/null 2>&1; then
        break
    fi
    sleep 1
done
if ((n == 120)); then
    echo "MariaDB did not become ready." >&2
    exit 1
fi

cd /var/cells
gosu 99:100 /usr/local/bin/pydio-upstream-entrypoint cells start &
cells_pid=$!

# If either service stops on its own, shut down its peer before Docker restarts.
set +e
wait -n "$db_pid" "$cells_pid"
status=$?
set -e
exit "$status"
