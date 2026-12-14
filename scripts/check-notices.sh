#!/usr/bin/env bash
# Ensure third-party notices and license pins stay present.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${root}"

fail=0

require_grep() {
  local file="$1"
  local pattern="$2"
  local msg="$3"
  if grep -Eq "${pattern}" "${file}"; then
    echo "OK: ${msg}"
  else
    echo "FAIL: ${msg}" >&2
    fail=1
  fi
}

if [[ ! -f THIRD_PARTY_NOTICES.md ]]; then
  echo "FAIL: missing THIRD_PARTY_NOTICES.md" >&2
  exit 1
fi

require_grep THIRD_PARTY_NOTICES.md 'LGPL-3.0' "Snap7 LGPL notice present"
require_grep THIRD_PARTY_NOTICES.md 'python-snap7' "python-snap7 notice present"
require_grep THIRD_PARTY_NOTICES.md 'MIT' "python-snap7 MIT license mentioned"
require_grep THIRD_PARTY_NOTICES.md 'f6ff90317ca5d54250f4dcd29209689a74e26d82' "Snap7 revision pinned in notices"
require_grep THIRD_PARTY_NOTICES.md '3\.8\.0' "python-snap7 version pinned in notices"
require_grep versions.yaml 'sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e' "debian base digest pinned"
require_grep versions.yaml 'sha256:44cf1793efa7c7a476bb0f2cff81443f4a072c90c1cb127e2924933daa3e8c64' "python base digest pinned"
require_grep SECURITY.md 'CRITICAL' "SECURITY.md defines release-blocking severity"

if [[ "${fail}" -ne 0 ]]; then
  exit 1
fi
echo "check-notices passed"
