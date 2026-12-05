#!/usr/bin/env bash
# hookyard handler: unwrap the raw agy payload from hookyard's envelope for
# scripts/session-backfill.sh, which reads agy's native fields.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
jq -c '.native // .' | "$here/../scripts/session-backfill.sh"
