#!/usr/bin/env bash
# Sign darwin release binaries with the Developer ID identity for notarization.
# Linux release host path; Darwin hosts sign via codesign in make release-sign.
set -euo pipefail

DIST_DIR="${DIST_DIR:-dist}"
KEYS_DIR="${RELEASE_SIGN_KEYS:-${HOME}/Dev/Sign-Keys-Certs/xyz-actitud}"
IDENTIFIER="${RELEASE_BINARY_IDENTIFIER:-xyz.actitud.construct}"
P12="${KEYS_DIR}/developer-id-application.p12"
P12_PASSWORD="${KEYS_DIR}/p12-password"
ENTITLEMENTS="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/entitlements.plist"

for f in "${P12}" "${P12_PASSWORD}" "${ENTITLEMENTS}"; do
	[[ -r "${f}" ]] || { echo "✗ missing/unreadable: ${f}" >&2; exit 1; }
done

bins=()
for arch in arm64 amd64; do
	if [[ -f "${DIST_DIR}/construct-darwin-${arch}" ]]; then
		bins+=("${DIST_DIR}/construct-darwin-${arch}")
	fi
done
if [[ ${#bins[@]} -eq 0 ]]; then
	echo "✗ no construct-darwin-{arm64,amd64} binaries in ${DIST_DIR}" >&2
	exit 1
fi

for bin in "${bins[@]}"; do
	signed=0
	for attempt in 1 2 3 4 5; do
		if rcodesign sign \
			--for-notarization \
			--code-signature-flags runtime \
			--binary-identifier "${IDENTIFIER}" \
			--entitlements-xml-file "${ENTITLEMENTS}" \
			--p12-file "${P12}" \
			--p12-password-file "${P12_PASSWORD}" \
			"${bin}"
		then
			signed=1
			break
		fi
		echo "rcodesign sign attempt ${attempt}/5 failed for ${bin} (tsa/network flake); retrying" >&2
		sleep 5
	done
	if [[ ${signed} -ne 1 ]]; then
		echo "✗ signing failed for ${bin}" >&2
		exit 1
	fi
	echo "✓ signed ${bin}"
done
