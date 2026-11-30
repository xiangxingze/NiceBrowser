#!/usr/bin/env bash
set -euo pipefail

exec uvicorn app.main:app \
  --host "${API_HOST:-127.0.0.1}" \
  --port "${API_PORT:-8000}"
