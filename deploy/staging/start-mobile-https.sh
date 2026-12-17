#!/usr/bin/env bash
set -euo pipefail

[[ $(hostname) == srv-kafka ]] || { echo 'Run on srv-kafka.' >&2; exit 1; }

site=hello-api.staging.koperasi-astra.com
origin_ip=10.1.16.109
name=hello-staging-mobile-https
config_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
tls_dir="$HOME/.local/share/hello-staging-mobile-tls"
gateway_dir=/etc/hello/gateway-assets
image=$(docker inspect --format '{{.Image}}' hello-staging-gateway)

openssl_trust=()
curl_trust=()
if [[ -f "$tls_dir/origin-ca.crt" ]]; then
    openssl_trust=(-CAfile "$tls_dir/origin-ca.crt")
    curl_trust=(--cacert "$tls_dir/origin-ca.crt")
fi

openssl verify "${openssl_trust[@]}" -purpose sslserver -verify_hostname "$site" \
    -untrusted "$tls_dir/server.crt" "$tls_dir/server.crt"
if docker container inspect "$name" >/dev/null 2>&1; then
    printf 'Container %s already exists. Inspect it before replacing it.\n' "$name" >&2
    exit 1
fi

options=(--network host --user 0:0 --read-only --cap-drop ALL
    --cap-add NET_BIND_SERVICE --cap-add DAC_READ_SEARCH
    --cap-add SETUID --cap-add SETGID --cap-add CHOWN --cap-add KILL
    --security-opt no-new-privileges --pids-limit 128 --memory 128m --cpus .5
    --tmpfs /tmp:rw,noexec,nosuid,size=32m
    --mount "type=bind,src=$tls_dir,dst=/origin-tls,readonly"
    --mount "type=bind,src=$config_dir/mobile-public-https.conf,dst=/etc/nginx/nginx.conf,readonly"
    --mount "type=bind,src=$config_dir/mobile-public-routes.conf,dst=/etc/nginx/mobile-public-routes.conf,readonly"
    --mount "type=bind,src=$gateway_dir/gateway-client.crt,dst=/gateway/gateway-client.crt,readonly"
    --mount "type=bind,src=$gateway_dir/gateway-client.key,dst=/gateway/gateway-client.key,readonly"
    --mount "type=bind,src=$gateway_dir/server-ca.crt,dst=/gateway/server-ca.crt,readonly"
    --entrypoint nginx)

docker run --rm "${options[@]}" "$image" -t
container=$(docker run -d --name "$name" --restart unless-stopped \
    --log-opt max-size=10m --log-opt max-file=3 \
    "${options[@]}" "$image" -g 'daemon off;')

for attempt in 1 2 3 4 5; do
    status=$(curl --silent --noproxy '*' --connect-timeout 1 --max-time 2 "${curl_trust[@]}" \
        --resolve "$site:443:$origin_ip" --output /dev/null --write-out '%{http_code}' \
        "https://$site/" || true)
    if [[ $status == 404 ]]; then
        printf 'Mobile HTTPS gateway is listening at %s:443.\n' "$origin_ip"
        exit 0
    fi
    sleep 1
done

docker rm -f "$container" >/dev/null
printf 'Mobile HTTPS readiness check failed at %s:443.\n' "$origin_ip" >&2
exit 1
