#!/usr/bin/env bash
# hookyard handler for scripts/diagram-guidance.sh. That script ignores its
# payload, so none is piped in (an unread pipe would SIGPIPE the unwrap).
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec "$here/../scripts/diagram-guidance.sh" </dev/null
