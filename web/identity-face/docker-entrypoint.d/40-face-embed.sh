#!/bin/sh
set -eu

api_upstream=${API_UPSTREAM:-http://api:3001}
case "$api_upstream" in
  http://*|https://*) ;;
  *) api_upstream="http://$api_upstream" ;;
esac
upstream_pattern='^https?://([a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?|\[[0-9a-fA-F:]+\])(:[0-9]{1,5})?$'
if [ "$(printf '%s' "$api_upstream" | tr -d '\r\n')" != "$api_upstream" ] ||
   ! printf '%s\n' "$api_upstream" | grep -Eq "$upstream_pattern"; then
  echo 'Invalid API_UPSTREAM: use an HTTP or HTTPS host and optional port, without a path.' >&2
  exit 1
fi

# Validate before substituting into nginx configuration. Never accept CSP syntax,
# paths, credentials, quotes, or nginx variables from origin-list values.
ancestors="'self'"
origin_pattern='^(https://[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?|https://\[::1\]|http://(localhost|127\.0\.0\.1|\[::1\]))(:[0-9]{1,5})?$'
# Local integration opt-in still requires each exact parent origin in the allowlist.
if [ "${FACE_EMBED_ALLOW_HTTP_PARENTS:-false}" = 'true' ]; then
  origin_pattern='^https?://([a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?|\[::1\])(:[0-9]{1,5})?$'
fi

if [ "${FACE_EMBED_ALLOW_ANY_ORIGIN:-false}" = 'true' ]; then
  ancestors="*"
else
old_ifs=$IFS
IFS=,
for origin in ${FACE_EMBED_ALLOWED_ORIGINS:-}; do
  origin=$(printf '%s' "$origin" | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')
  [ -n "$origin" ] || continue
  if [ "$(printf '%s' "$origin" | tr -d '\r\n')" != "$origin" ] || ! printf '%s\n' "$origin" | grep -Eq "$origin_pattern"; then
    echo 'Invalid FACE_EMBED_ALLOWED_ORIGINS: use exact HTTPS origins, localhost, or explicitly enable HTTP parent origins for local testing.' >&2
    exit 1
  fi
  ancestors="$ancestors $origin"
done
IFS=$old_ifs
fi
config_tmp=$(mktemp /etc/nginx/conf.d/.face-embed.XXXXXX)
trap 'rm -f "$config_tmp"' EXIT
sed -e "s|__FACE_EMBED_ANCESTORS__|$ancestors|g" \
    -e "s|__API_UPSTREAM__|$api_upstream|g" /etc/nginx/face-embed.conf.template > "$config_tmp"
mv "$config_tmp" /etc/nginx/conf.d/default.conf
