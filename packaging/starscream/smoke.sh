#!/usr/bin/env bash
set -euo pipefail
image=$1
name=pydio-baseline-smoke
data="$(mktemp -d)"
cleanup() {
    local rc=$?
    if ((rc != 0)); then docker logs "$name" || :; fi
    docker rm -f "$name" >/dev/null 2>&1 || :
    sudo rm -rf -- "$data"
}
trap cleanup EXIT
mkdir -m 0777 "$data/archive" "$data/archive/pydio"
docker run --rm --entrypoint cells "$image" version
pdf_fixture="$(realpath data/search/dao/testdata/search-mixed.pdf)"
docker run --rm --entrypoint sh --mount "type=bind,src=$pdf_fixture,dst=/fixture.pdf,readonly" "$image" -ec '
    pdftotext /fixture.pdf - | grep -F "NATIVE TEXT ANCHOR"
    pdftoppm -f 2 -l 2 -singlefile -scale-to 2500 -gray -png /fixture.pdf |
        OMP_THREAD_LIMIT=1 tesseract stdin stdout -l eng | grep -F "SCANNED ORCHARD"
'
docker run -d --name "$name" --init \
    -p 127.0.0.1:18080:8080 \
    -e CELLS_SITE_BIND=:8080 -e CELLS_SITE_NO_TLS=1 \
    -e CELLS_SITE_EXTERNAL=http://127.0.0.1:18080 \
    -e MARIADB_DATABASE=cells -e MARIADB_USER=cells \
    -e MARIADB_PASSWORD=isolated-smoke-test -e MARIADB_ROOT_PASSWORD=isolated-smoke-root \
    --mount "type=bind,src=$data/archive,dst=/archive" \
    "$image"
for ((i=0; i<120; i++)); do
    if curl -fsSL --max-time 3 -o /dev/null http://127.0.0.1:18080/; then exit 0; fi
    [[ "$(docker inspect -f '{{.State.Running}}' "$name")" == true ]] || exit 1
    sleep 2
done
exit 1
