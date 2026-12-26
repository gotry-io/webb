#!/bin/sh
# Checks an image of webb as compose.yaml runs it: that it refuses to be open to others
# without a token, reads a page that its scripts write, in a sandboxed Chromium, keeps
# its data when it starts again, and stops when it is told to.
#
#   packaging/check-image.sh webb
#
# It needs Docker with Compose, curl and jq, and nothing from the internet but the image
# of a small web server.
set -eu
cd "$(dirname "$0")"
image=$1

work=$(mktemp -d)
WEBB_TOKEN=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
export WEBB_TOKEN
# In curl's own file, since a command line can be seen by others.
echo "header = \"Authorization: Bearer $WEBB_TOKEN\"" > "$work/curl"
cat > "$work/index.html" << 'EOF'
<!doctype html>
<title>Shop</title>
<div id="root"></div>
<script>
	document.getElementById("root").innerHTML = "<main><h1>Shop</h1><p>The price is " + 6 * 7 + " euros.</p></main>";
</script>
EOF
chmod -R go+rX "$work"
cat > "$work/check.yaml" << EOF
services:
  webb:
    image: $image
    command: [serve, --listen, 0.0.0.0:9322, --data, /data, --allow-host, pages]
    ports: !override [127.0.0.1::9322]
  pages:
    image: busybox:1.38@sha256:850f8d5ddea5167d5818f023fbbf809d9dcffc9d3c844e597e26b27b401ab7d5
    command: httpd -f -p 80 -h /www
    volumes: ["$work/index.html:/www/index.html:ro"]
EOF

compose() { docker compose --project-name webb-check --file compose.yaml --file "$work/check.yaml" --progress quiet "$@"; }
ask() {
	path=$1
	shift
	curl -sS --fail-with-body --max-time 90 --config "$work/curl" "http://$(compose port webb 9322)$path" "$@"
}
fail() {
	echo "failed: $1" >&2
	compose logs webb >&2
	exit 1
}
trap 'compose down --volumes --timeout 0; rm -rf "$work"' EXIT

without=$(docker run --detach "$image")
sleep 3
status=$(docker inspect --format '{{.State.Status}} {{.State.ExitCode}}' "$without")
said=$(docker logs "$without" 2>&1)
docker rm --force --volumes "$without" > /dev/null
[ "$status" = "exited 2" ] || fail "without a token it is $status"
printf '%s\n' "$said" | grep -q WEBB_TOKEN || fail "without a token it says: $said"

compose up --detach --wait || fail "it does not become healthy"

page=$(ask /v1/scrape --data '{"url": "http://pages/"}') || fail "the page was not read: $page"
printf '%s\n' "$page" | jq --exit-status '.markdown | contains("The price is 42 euros.")' > /dev/null || fail "the page was read as: $page"
picture=$(ask /v1/scrape --data '{"url": "http://pages/", "formats": ["screenshot"]}') || fail "there is no screenshot: $picture"
printf '%s\n' "$picture" | jq --exit-status '.screenshot | startswith("data:image/png;base64,")' > /dev/null || fail "there is no screenshot"

# Chromium is still there for a minute. Its sandbox is a user namespace beside webb's.
spaces=$(compose exec -T webb sh -c 'readlink /proc/[0-9]*/ns/user' | sort -u | wc -l)
[ "$spaces" -gt 1 ] || fail "Chromium runs without its sandbox"

crawl=$(ask /v1/crawls --data '{"url": "http://pages/"}' | jq --raw-output .id)
compose restart webb
compose up --detach --wait || fail "it does not start again"
ask "/v1/crawls/$crawl" > /dev/null || fail "the crawl is gone after a restart"

container=$(compose ps --quiet webb)
compose stop webb
status=$(docker inspect --format '{{.State.ExitCode}}' "$container")
[ "$status" = 0 ] || fail "it stopped with status $status"
echo "$image is in order"
