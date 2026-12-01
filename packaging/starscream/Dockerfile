FROM golang:1.25.0-bookworm AS build
WORKDIR /src
COPY . .
ARG SOURCE_REVISION
RUN test -n "$SOURCE_REVISION" && \
    GOOS=linux GOARCH=amd64 make linux-amd64 CELLS_VERSION=4.4.18 GITREV="$SOURCE_REVISION"

FROM pydio/cells:4.4.18 AS upstream

FROM mariadb:11.4.14
LABEL org.opencontainers.image.source="https://github.com/Tedward747/pydio"
COPY --from=build /src/cells /usr/local/bin/cells
COPY --from=upstream /opt/pydio/bin/docker-entrypoint.sh /usr/local/bin/pydio-upstream-entrypoint
RUN apt-get update && apt-get install -y --no-install-recommends poppler-utils tesseract-ocr tesseract-ocr-eng \
    && rm -rf /var/lib/apt/lists/*
RUN (getent group 100 >/dev/null || groupadd -g 100 unraid-users) \
    && (getent passwd 99 >/dev/null || useradd -u 99 -g 100 -d /var/cells -M cells) \
    && command -v gosu && cells version
COPY packaging/starscream/start.sh /usr/local/bin/start-pydio-archive
ENV CELLS_WORKING_DIR=/var/cells HOME=/var/cells CADDYPATH=/var/cells/certs
EXPOSE 8080
ENTRYPOINT ["/bin/bash", "/usr/local/bin/start-pydio-archive"]
CMD []
