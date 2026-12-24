#!/usr/bin/env bash
# Builds the web UI and embeds it into the server.
set -euo pipefail
cd "$(dirname "$0")/../web"

npm run build-prod
statik -m -src="../web/dist" -f -dest="../server/embed" -p web -ns web
echo "Web build finished."
