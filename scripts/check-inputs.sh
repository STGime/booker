#!/usr/bin/env bash
# Browser date/time inputs follow the browser locale (mm/dd/yyyy, AM/PM in
# en-US). Use packages/dateinput/DateInput.svelte and the TimeInput
# components instead (CLAUDE.md rule 3).
set -euo pipefail
cd "$(dirname "$0")/.."
if git grep -n -E "type=[\"'](date|time|datetime-local)[\"']" -- apps packages ':!*/node_modules/*' ':!*/dist/*'; then
  echo "ERROR: use DateInput/TimeInput instead of browser date/time inputs" >&2
  exit 1
fi
