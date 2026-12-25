# The server image. `make docker` builds it from server/ as the context, with
# the static binaries it compiled under build/docker/; see README Docker.
#
# ffmpeg is Jellyfin's build (GPL-3.0-or-later), from Jellyfin's apt
# repository: a current release with libx264 and libx265, and the VAAPI, Quick
# Sync, NVENC and AMF hardware paths, Intel's media driver included on amd64.
# NOTICE says where its source is.
FROM debian:trixie-slim

ARG TARGETARCH
ARG VERSION
ARG JELLYFIN_FFMPEG_VERSION=8.1.3-2-trixie

ADD --chmod=0644 --checksum=sha256:a0cde241ae297fa6f0265c0bf15ce9eb9ee97c008904a59ab367a67d59532839 \
    https://repo.jellyfin.org/jellyfin_team.gpg.key /usr/share/keyrings/jellyfin.asc

# procps gives the server pkill; avahi-utils its Bonjour advertiser; tini
# reaps the encoders and shells it leaves behind; wget answers HEALTHCHECK.
RUN set -eux; \
    apt-get update; \
    apt-get install --yes --no-install-recommends ca-certificates; \
    printf '%s\n' 'Types: deb' 'URIs: https://repo.jellyfin.org/debian' 'Suites: trixie' \
        'Components: main' "Architectures: $TARGETARCH" 'Signed-By: /usr/share/keyrings/jellyfin.asc' \
        > /etc/apt/sources.list.d/jellyfin.sources; \
    apt-get update; \
    apt-get install --yes --no-install-recommends \
        "jellyfin-ffmpeg8=$JELLYFIN_FFMPEG_VERSION" avahi-utils procps tini tzdata wget; \
    rm -rf /var/lib/apt/lists/*; \
    ln -s /usr/lib/jellyfin-ffmpeg/ffmpeg /usr/lib/jellyfin-ffmpeg/ffprobe /usr/local/bin/; \
    useradd --system --uid 1000 --user-group --home-dir /data --no-create-home rabbit-ears; \
    install -d -o rabbit-ears -g rabbit-ears /data

COPY --chmod=0755 build/docker/linux-$TARGETARCH/rabbit-ears /usr/local/bin/rabbit-ears
COPY docker/NOTICE build/docker/LICENSE /usr/share/doc/rabbit-ears/

LABEL org.opencontainers.image.title="Rabbit Ears server" \
    org.opencontainers.image.source=https://github.com/rabbitears-media/server \
    org.opencontainers.image.version=$VERSION \
    org.opencontainers.image.licenses="MIT AND GPL-3.0-or-later"

ENV RABBIT_EARS_DB=/data/rabbit-ears.db \
    RABBIT_EARS_PORT=8477
VOLUME /data
EXPOSE 8477/tcp 8477/udp
USER rabbit-ears
WORKDIR /data

HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --start-interval=2s \
    CMD wget --quiet --tries=1 --output-document=/dev/null "http://127.0.0.1:$RABBIT_EARS_PORT/api/v2/health" || exit 1

ENTRYPOINT ["/usr/bin/tini", "--", "rabbit-ears"]
