#!/usr/bin/env bash
# Fails if a name from packages/brand/forbidden-names.txt is hard-coded outside packages/brand/.
set -euo pipefail
cd "$(dirname "$0")/.."
status=0
while IFS= read -r name; do
  [[ -z "$name" || "$name" == \#* ]] && continue
  if git grep -n -i -F -- "$name" -- ':!packages/brand/' ':!*.lock' ':!package-lock.json'; then
    echo "ERROR: hard-coded product name '$name' found (use packages/brand/brand.json)" >&2
    status=1
  fi
done < packages/brand/forbidden-names.txt
exit $status
