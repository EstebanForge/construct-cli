#!/usr/bin/env bash
# Merge darwin slices into the universal binary, package release zips, notarize
# the universal zip, and regenerate checksums. The shipped zip is the submitted
# zip: the notary ticket binds to the binary hash, bare executables cannot be
# stapled, and Gatekeeper validates Developer ID downloads online.
# Runs on the Linux release host (rcodesign + llvm-lipo).
set -euo pipefail

DIST_DIR="${DIST_DIR:-dist}"
KEYS_DIR="${RELEASE_SIGN_KEYS:-${HOME}/Dev/Sign-Keys-Certs/xyz-actitud}"
IDENTIFIER="${RELEASE_BINARY_IDENTIFIER:-xyz.actitud.construct}"
VERSION="${VERSION:-$(cat VERSION)}"
P12="${KEYS_DIR}/developer-id-application.p12"
P12_PASSWORD="${KEYS_DIR}/p12-password"
ENTITLEMENTS="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/entitlements.plist"
API_KEY="${KEYS_DIR}/asc-api-key.json"

if [[ "$(uname)" != "Linux" ]]; then
	echo "✗ darwin notarization runs on the Linux release host" >&2
	exit 1
fi
command -v rcodesign >/dev/null || { echo "✗ rcodesign not found" >&2; exit 1; }
LIPO="$(command -v llvm-lipo || command -v lipo || true)"
if [[ -z "${LIPO}" ]]; then
	echo "✗ llvm-lipo or lipo not found" >&2
	exit 1
fi

for f in "${P12}" "${P12_PASSWORD}" "${ENTITLEMENTS}" "${API_KEY}"; do
	[[ -r "${f}" ]] || { echo "✗ missing/unreadable: ${f}" >&2; exit 1; }
done

ARM64="${DIST_DIR}/construct-darwin-arm64"
AMD64="${DIST_DIR}/construct-darwin-amd64"
FAT="${DIST_DIR}/construct"
for bin in "${ARM64}" "${AMD64}"; do
	[[ -f "${bin}" ]] || { echo "✗ missing ${bin}; run 'make release-sign RELEASE_SIGN=1' first" >&2; exit 1; }
done

# lipo invalidates the per-slice signatures, so the merged binary is re-signed
"${LIPO}" -create -output "${FAT}" "${ARM64}" "${AMD64}"
signed=0
for attempt in 1 2 3 4 5; do
	if rcodesign sign \
		--for-notarization \
		--code-signature-flags runtime \
		--binary-identifier "${IDENTIFIER}" \
		--entitlements-xml-file "${ENTITLEMENTS}" \
		--p12-file "${P12}" \
		--p12-password-file "${P12_PASSWORD}" \
		"${FAT}"
	then
		signed=1
		break
	fi
	echo "rcodesign sign attempt ${attempt}/5 failed (tsa/network flake); retrying" >&2
	sleep 5
done
if [[ ${signed} -ne 1 ]]; then
	echo "✗ signing failed for ${FAT}" >&2
	exit 1
fi

(cd "${DIST_DIR}" \
	&& zip -q -X construct-cli-macos-universal.zip construct \
	&& zip -q -X "construct-darwin-arm64-${VERSION}.zip" construct-darwin-arm64 \
	&& zip -q -X "construct-darwin-amd64-${VERSION}.zip" construct-darwin-amd64)

echo "submitting ${DIST_DIR}/construct-cli-macos-universal.zip to Apple notary"
submitted=0
for attempt in 1 2 3 4 5; do
	if submit_out="$(rcodesign notary-submit --api-key-file "${API_KEY}" "${DIST_DIR}/construct-cli-macos-universal.zip" 2>&1)"; then
		submitted=1
		break
	fi
	echo "notary submit attempt ${attempt}/5 failed (network flake); retrying" >&2
	sleep 8
done
if [[ ${submitted} -ne 1 ]]; then
	echo "${submit_out}" >&2
	echo "✗ notary submit failed" >&2
	exit 1
fi
submission_id="$(grep -oE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}' <<<"${submit_out}" | head -1)"
if [[ -z "${submission_id}" ]]; then
	echo "${submit_out}" >&2
	echo "✗ could not read submission id from notary submit output" >&2
	exit 1
fi
echo "submission id: ${submission_id}"

# rcodesign has no request retry and the host's IPv6 route to Apple flaps
wait_ok=0
for attempt in $(seq 1 20); do
	if rcodesign notary-wait --api-key-file "${API_KEY}" --max-wait-seconds 60 "${submission_id}" >/dev/null 2>&1; then
		wait_ok=1
		break
	fi
	sleep 10
done
if [[ ${wait_ok} -ne 1 ]]; then
	echo "✗ notary polling kept failing (network); resume later with:" >&2
	echo "  rcodesign notary-wait --api-key-file ${API_KEY} ${submission_id}" >&2
	exit 1
fi

final_state="$(rcodesign notary-list --api-key-file "${API_KEY}" 2>/dev/null | grep "${submission_id}" | awk '{print $NF}' || true)"
if [[ "${final_state,,}" != "accepted" ]]; then
	rcodesign notary-log --api-key-file "${API_KEY}" "${submission_id}" 2>&1 | tail -40 >&2 || true
	echo "✗ notarization verdict: ${final_state:-unknown}" >&2
	exit 1
fi
echo "✓ notarization Accepted: ${submission_id}"

rm -f "${FAT}"
if (cd "${DIST_DIR}" && shopt -s nullglob && zips=(*.zip) && [[ ${#zips[@]} -gt 0 ]] && sha256sum "${zips[@]}" > checksums.txt); then
	echo "✓ checksums.txt regenerated in ${DIST_DIR}/"
fi
echo "next: gh release create <tag> ${DIST_DIR}/* --generate-notes"
