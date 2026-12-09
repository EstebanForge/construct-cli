default:
    @just --list

# Build construct binary
build:
    make build

# Build, sign, and install to ~/.local/bin
build-signed:
    make build-signed

# Format Go code
fmt:
    make fmt

# Run go vet
vet:
    make vet

# Run golangci-lint
lint:
    make lint

# Run all tests
test:
    make test

# Run unit tests only
test-unit:
    make test-unit

# Full check pipeline (fmt -> vet -> lint -> test -> build)
check:
    make check

# Local CI gate
ci: check

# Build optimized release binary for current platform
build-release:
    make build-release

# Cross-build darwin arm64+amd64 (zig + macOS SDK tbd shims)
build-darwin-zig:
    make build-darwin-zig

# Sign darwin release binaries in dist/ (Developer ID; DIST_DIR=... just release-sign)
release-sign:
    make release-sign RELEASE_SIGN=1

# Notarize the universal zip and regenerate checksums (DIST_DIR=... just notarize-release)
notarize-release:
    make notarize-release RELEASE_NOTARIZE=1

# Full local darwin release pipeline: build, sign, notarize
release-darwin: build-darwin-zig release-sign notarize-release
