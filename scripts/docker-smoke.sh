#!/usr/bin/env bash
# Smoke-tests a server image: its ffmpeg encodes what the server asks of it,
# it runs as a user other than root, and a container from it answers health,
# turns healthy and stops cleanly on SIGTERM.
#
# Usage: docker-smoke.sh <image> <version>
set -euo pipefail

image="${1:?usage: docker-smoke.sh <image> <version>}"
version="${2:?usage: docker-smoke.sh <image> <version>}"
name="rabbit-ears-smoke-$$"
port=18477

fail() { echo "docker-smoke: $*" >&2; exit 1; }
run() { docker run --rm --entrypoint "$1" "$image" "${@:2}"; }
cleanup() { docker rm --force --volumes "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT

echo "version"
got="$(docker run --rm "$image" --version)"
[ "$got" = "rabbit-ears $version" ] || fail "--version: got '$got', want 'rabbit-ears $version'"

echo "user"
[ "$(run id -u)" != 0 ] || fail "runs as root"

echo "ffmpeg"
major="$(run ffmpeg -version | sed -n 's/^ffmpeg version \([0-9]*\).*/\1/p')"
[ "${major:-0}" -ge 7 ] || fail "ffmpeg major version '$major' is below 7"
run ffprobe -version >/dev/null || fail "no ffprobe"
encoders="$(run ffmpeg -hide_banner -encoders)"
for e in libx264 libx265 aac ac3 eac3 flac mjpeg webvtt; do
    grep -qE "^ [A-Z.]{6} $e( |$)" <<<"$encoders" || fail "ffmpeg lacks the $e encoder"
done
installed="$(run dpkg-query --showformat='${Version}' --show jellyfin-ffmpeg8)"
upstream="${installed%-*}"
grep -qF "v$upstream" <<<"$(run cat /usr/share/doc/rabbit-ears/NOTICE)" \
    || fail "NOTICE does not name the source tag of jellyfin-ffmpeg8 $installed"

echo "transcode"
# The shapes the server makes: H.264 and AAC in fragmented MP4, HEVC in
# Matroska; each read back by ffprobe.
streams="$(run sh -ec '
    cd /tmp
    ffmpeg -v error -f lavfi -i testsrc2=size=320x240:rate=24:duration=2 -f lavfi -i sine=duration=2 \
        -c:v libx264 -preset veryfast -c:a aac -movflags +frag_keyframe+empty_moov out.mp4
    ffmpeg -v error -i out.mp4 -c:v libx265 -preset ultrafast -x265-params log-level=error -an out.mkv
    for f in out.mp4 out.mkv; do ffprobe -v error -show_entries stream=codec_name -of csv=p=0 "$f"; done | tr "\n" " "
')"
[ "$streams" = "h264 aac hevc " ] || fail "transcode made '$streams', want h264, aac and hevc"

echo "serve"
docker run --detach --name "$name" --publish "127.0.0.1:$port:8477" "$image" >/dev/null
health=""
for _ in $(seq 60); do
    health="$(docker inspect --format '{{.State.Health.Status}}' "$name")"
    [ "$health" = healthy ] && break
    [ "$(docker inspect --format '{{.State.Running}}' "$name")" = true ] || { docker logs "$name" >&2; fail "container exited"; }
    sleep 2
done
[ "$health" = healthy ] || { docker logs "$name" >&2; fail "not healthy after 120s: $health"; }
curl --fail --silent --show-error "http://127.0.0.1:$port/api/v2/health" >/dev/null || fail "health does not answer on the published port"

echo "stop"
start="$(date +%s)"
docker stop --timeout 20 "$name" >/dev/null
took=$(( $(date +%s) - start ))
code="$(docker inspect --format '{{.State.ExitCode}}' "$name")"
[ "$code" = 0 ] || { docker logs "$name" >&2; fail "exited $code on SIGTERM"; }
[ "$took" -lt 15 ] || fail "took ${took}s to stop on SIGTERM"
grep -q "Shutting down" <<<"$(docker logs "$name" 2>&1)" || fail "no orderly shutdown in the log"

echo "docker-smoke: $image passed"
