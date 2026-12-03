#!/usr/bin/env bash
set -euo pipefail

DOMAIN="gps.wmsa-surf.com"
EXPECTED_IP="43.142.114.211"
EMAIL="${1:-}"

RESOLVED="$(getent ahosts "$DOMAIN" 2>/dev/null | awk '{print $1}' | sort -u | tr '\n' ' ' || true)"
if [[ -z "$RESOLVED" ]]; then
  echo "ERROR: $DOMAIN has no DNS A record yet. Point A record to $EXPECTED_IP first." >&2
  exit 1
fi
echo "Resolved $DOMAIN -> $RESOLVED"

sudo mkdir -p /var/www/certbot
if [[ -n "$EMAIL" ]]; then
  sudo certbot --nginx -d "$DOMAIN" --non-interactive --agree-tos -m "$EMAIL" --redirect
else
  sudo certbot --nginx -d "$DOMAIN" --non-interactive --agree-tos --register-unsafely-without-email --redirect
fi

sudo nginx -t
sudo systemctl reload nginx
echo "HTTPS enabled! Testing https://$DOMAIN/api/v1/health ..."
curl -fsS "https://$DOMAIN/api/v1/health"
echo
