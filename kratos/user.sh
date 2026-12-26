#!/bin/sh
# Grant or revoke the GeekDomainWatch admin role on a standalone Kratos identity.
# Usage:
#   docker compose exec kratos sh /etc/config/kratos/user.sh promote <email>
#   docker compose exec kratos sh /etc/config/kratos/user.sh list
set -eu

ADMIN="http://127.0.0.1:4434"
cmd="${1:-}"

case "$cmd" in
  list)
    wget -qO- "$ADMIN/admin/identities"
    echo
    ;;
  promote)
    email="${2:-}"
    if [ -z "$email" ]; then
      echo "usage: $0 promote <email>" >&2
      exit 1
    fi
    id=$(kratos list identities --endpoint "$ADMIN" --format json \
      | tr '{' '\n' | grep -i "\"email\":\"$email\"" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p' | head -n1)
    if [ -z "$id" ]; then
      echo "identity not found for $email (register first at http://localhost:4455/registration)" >&2
      exit 1
    fi
    kratos patch identity "$id" --endpoint "$ADMIN" \
      --patch '[{"op":"replace","path":"/metadata_public/role","value":"admin"}]' \
      || kratos patch identity "$id" --endpoint "$ADMIN" \
      --patch '[{"op":"add","path":"/metadata_public","value":{"role":"admin"}}]'
    echo "Promoted $email ($id) to admin."
    ;;
  *)
    echo "usage: $0 [list | promote <email>]" >&2
    exit 1
    ;;
esac
