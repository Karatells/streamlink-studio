#!/usr/bin/env bash
# Checks an image: docker/test.sh <image>
# A real recording of a test stream goes through a restart and a crash and has to stay one video without gaps.
set -euo pipefail
image=$1
id=studio-test-$$
tmp=$(mktemp -d)
api=http://127.0.0.1:18080/api
auth=(-sS --fail-with-body -u admin:secret)
trap 'code=$?; [ $code = 0 ] || docker logs $id 2>&1 | tail -40; docker rm -fv $id $id-src >/dev/null 2>&1; docker network rm $id >/dev/null 2>&1; sudo rm -rf "$tmp"; exit $code' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
healthy() {
  for _ in $(seq 60); do [ "$(docker inspect -f '{{.State.Health.Status}}' $id)" = healthy ] && return; sleep 0.5; done
  fail "not healthy"
}

docker network create $id >/dev/null
docker run -d --name $id-src --network $id --entrypoint sh "$image" -c '
  mkdir /tmp/w; cd /tmp/w; python3 -m http.server 80 >/dev/null 2>&1 &
  cd /tmp/w; exec ffmpeg -v error -re -f lavfi -i testsrc=s=320x180:r=30 -f lavfi -i sine=r=44100 -t 300 \
    -c:v libx264 -preset ultrafast -g 60 -pix_fmt yuv420p -c:a aac -f hls -hls_time 2 -hls_list_size 60 live.m3u8' >/dev/null

mkdir "$tmp/data" # a folder of another user, as after "docker compose up" by root
sudo chown 0:0 "$tmp/data"
docker run -d --name $id --network $id -p 127.0.0.1:18080:8080 -v "$tmp/data:/data" --stop-timeout 60 \
  -e STUDIO_USER=admin -e STUDIO_PASS=secret -e PUID=1234 -e PGID=1235 -e TZ=Europe/Kyiv "$image" >/dev/null
healthy
curl "${auth[@]}" $api/version | tee "$tmp/version"; echo
jq -e '.streamlink.found and .ffmpeg.found' "$tmp/version" >/dev/null || fail "streamlink or ffmpeg is missing"
[ "$(curl -s -o /dev/null -w '%{http_code}' $api/state)" = 401 ] || fail "open without a password"
[ "$(curl "${auth[@]}" $api/update | jq -r '"\(.can_update) \(.reason)"')" = "false docker" ] || fail "the panel offers to replace itself"
docker exec $id sh -c 'ps -o user,args | grep "[s]treamlink-studio$" | grep -q "^1234"' || fail "runs as another user"
[ "$(curl "${auth[@]}" $api/listen | jq .docker)" = true ] || fail "does not notice the network of Docker"
docker exec $id date +%Z | grep -q "^EE" || fail "time zone"
docker exec $id streamlink --plugin-dir /data/plugins --can-handle-url https://www.patreon.com/someone || fail "Patreon plugin"

sleep 6
curl "${auth[@]}" -H 'Content-Type: application/json' -d "{\"url\":\"http://$id-src/live.m3u8\",\"name\":\"live\",\"auto_record\":true}" $api/channels >/dev/null
recording() {
  for _ in $(seq 60); do curl "${auth[@]}" $api/state | jq -e '.active | length == 1' >/dev/null && return; sleep 0.5; done
  fail "not recording: $1"
}
recording start; sleep 8
echo "restart"; docker restart -t 60 $id >/dev/null; healthy; recording "after the restart"; sleep 8
echo "crash"; docker kill $id >/dev/null; docker start $id >/dev/null; healthy; recording "after the crash"; sleep 8
channel=$(curl "${auth[@]}" $api/state | jq -r '.active[0].id')
curl "${auth[@]}" -X POST $api/channels/$channel/stop >/dev/null
for _ in $(seq 40); do n=$(sudo find "$tmp/data/recordings" -maxdepth 1 -name '*.mp4' | wc -l); [ "$n" -gt 0 ] && break; sleep 0.5; done
sleep 1
sudo ls -ln "$tmp/data/recordings"
[ "$(sudo find "$tmp/data/recordings" -maxdepth 1 -type f | wc -l)" = 1 ] || fail "expected exactly one video"
file=$(sudo find "$tmp/data/recordings" -name '*.mp4' -printf '%f')
[ "$(sudo stat -c %u:%g "$tmp/data/recordings/$file")" = 1234:1235 ] || fail "wrong owner"
# 30 frames per second: 0.033 s between frames, 0.067 s if one is lost. The sound may move a joint by up to 0.023 s
docker exec $id ffprobe -v error -select_streams v -show_entries packet=pts_time -of csv=p=0 "/data/recordings/$file" | tr -d , | sort -n |
  awk 'NR>1 && $1-p>.06 {print "gap at", p, $1-p; bad=1} {p=$1} END {print NR, "frames,", p, "s"; exit bad || p<20}' || fail "the video has gaps or is too short"

start=$(date +%s); docker stop -t 60 $id >/dev/null
[ $(($(date +%s) - start)) -lt 20 ] || fail "stops too slowly"
[ "$(docker inspect -f '{{.State.ExitCode}}' $id)" = 0 ] || fail "exit code"

# in the network of the server, on one device only
docker rm $id >/dev/null
docker run -d --name $id --network host -e STUDIO_ADDR=lo:18082 "$image" >/dev/null
healthy
[ "$(curl -sS http://127.0.0.1:18082/api/listen | jq -c '[.docker, .hosts]')" = '[false,["lo"]]' ] || fail "network of the server"
ip=$(hostname -I | awk '{print $1}')
! curl -s -m 3 -o /dev/null "http://$ip:18082/healthz" || fail "open on $ip too"
docker rm -fv $id >/dev/null

compose=$(dirname "$0")/../docker-compose.yml
STUDIO_PUBLISH=127.0.0.1:18083 docker compose -f "$compose" config --format json |
  jq -e '.services[].ports[0] | .host_ip == "127.0.0.1" and .published == "18083"' >/dev/null || fail "docker-compose.yml: address"

# as a fixed user, with a volume
docker run -d --name $id --user 1000:1000 -v /data "$image" >/dev/null 2>&1 || fail "does not start with --user"
sleep 2; docker logs $id 2>&1 | grep -q "cannot create" && echo "note: --user needs a folder that belongs to this user"
echo "OK: $image"
