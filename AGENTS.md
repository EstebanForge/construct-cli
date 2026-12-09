# AGENTS.md

## Build & Test (`just` recipes)
- List recipes: `just`
- Build: `just build` (outputs `bin/construct`, unsigned local build)
- Lint: `just lint` (golangci-lint)
- Format: `just fmt`
- Vet: `just vet`
- Test: `just test` or `just test-unit`
- Full checks / Local CI: `just check` or `just ci` (`fmt -> vet -> lint -> test -> build`)

Or via direct Makefile targets:
- Build: `make build` (outputs `bin/construct`, unsigned local build)
- Sign (optional, macOS): `make sign` or `make build-signed`
- Lint: `make lint` (golangci-lint)
- Full checks: `make check` or `./scripts/checks.sh` (`fmt -> vet -> lint -> test -> build`)
- CI alias: `make ci` (same as `make check`)
- Test: `make test` (`go mod download`, `go mod verify`, then `go test ./...`; `-race` when CGO is enabled)
- Unit only: `make test-unit` or `go test ./internal/...`
- Integration only: `make test-integration`
- Single test: `go test -run TestName ./internal/path/...`
- Single package: `go test -v ./internal/config`
- Coverage: `make test-coverage` (outputs `coverage.html`)

## Code Style
- Format: `make fmt` (`go fmt ./...`, then `goimports -w .` if installed)
- Naming: MixedCaps (no underscores), Uppercase=exported, lowercase=unexported
- Errors: Always check, use `fmt.Errorf("context: %w", err)` for wrapping
- Comments: `// Package name` at top, godoc for exported funcs
- Interfaces: Single-method interfaces end with `-er` suffix
- Testing: `TestXxx` funcs, `BenchmarkXxx` for benches
- Line length: No limit, let `gofmt` wrap

## PATH Construction
- PATH is hardcoded and must be kept in sync across these files:
- `internal/env/env.go` (BuildConstructPath)
- `internal/templates/entrypoint.sh`
- `internal/templates/docker-compose.yml`
- `internal/templates/Dockerfile`

## Conditional Host Mounts
- `internal/runtime/runtime.go` (`GenerateDockerComposeOverride`) adds host→container bind-mounts that activate only when the host path exists (no config flag): host global gitignore → `/home/construct/.config/git/ignore:ro` (`getGlobalGitIgnorePath`), and host qmd GGUF model cache `~/.cache/qmd/models` → `/home/construct/.cache/qmd/models` (`getQmdModelsPath`, RW so lazily-fetched reranker/generation models write back to the shared host cache).
- Every conditional mount must also be added to the `overrideInputs` struct and `hashOverrideInputs`, or `docker-compose.override.yml` will not regenerate when the host path appears/disappears.
- To add a new auto-mount: write a `getXPath() (string, bool)` helper (resolve `$HOME`/XDG, `os.Stat` + `IsDir`), add the field + hash line, and append the mount in BOTH the `linux` and `darwin` volume blocks (linux carries `selinuxSuffix`, darwin omits it).

## Terminal Identity Forwarding
- `internal/agent/engine.go` (`terminalIdentityEnvFlags`) auto-forwards host terminal-identity markers (`KITTY_WINDOW_ID`, `GHOSTTY_RESOURCES_DIR`, `TERM_PROGRAM`) into the container as `-e` flags so in-container TUIs / pi extensions can detect the outer terminal (kitty-graphics inline images, etc.).
- Wired into BOTH launch paths: `e.buildRunFlags` (direct `compose run`) and `startDaemonBackground` (daemon `compose run -d`, so `docker exec` sessions inherit it).
- `TERM` is intentionally NOT forwarded (terminfo mismatch risk; identity vars suffice for detection). Users who need it: add `TERM` to `env_passthrough` and install `ncurses-term`/`kitty-terminfo` in the image.

## Host Loopback Forwarding (browser → host dev sites)
- Chromium hardcodes `localhost` and `*.localhost` to `127.0.0.1` (RFC 6761), bypassing `/etc/hosts`, DNS, `dnsmasq`, and `--host-resolver-rules`. So DNS-layer fixes (extra_hosts, host_aliases) CANNOT make a headless browser (agent-browser) reach host dev sites like `http://hyperpress.localhost`. They only help non-browser tools (curl/git/MCP).
- Solution: blind TCP relays on the container's `127.0.0.1` → `host.docker.internal`, launched by `internal/templates/entrypoint.sh` (socat, next to the SSH bridge). Blind relay preserves HTTP Host header + TLS SNI, so host vhost routers and certs see the real hostname.
- Config: `[sandbox] host_loopback_ports` (list of ints, default `[80, 443]`). Same port both sides. Add non-standard ports (e.g. `3000`) as needed. Empty list disables.
- Plumbing:
  - `internal/config/config.go` — `HostLoopbackPorts` field + default.
  - `internal/runtime/runtime.go` (`GenerateDockerComposeOverride`) — emits `CONSTRUCT_LOOPBACK_PORTS` env + `cap_add: NET_BIND_SERVICE` (consolidated with strict-mode `NET_ADMIN` via a `caps` slice — never write two `cap_add:` blocks). `LoopbackPorts` is part of `overrideInputs`/`hashOverrideInputs` so changing the list regenerates the override.
  - `internal/templates/Dockerfile` — installs `libcap2-bin` (provides the `setcap` binary). The file cap is **not** applied at build time: BuildKit's default sandbox blocks file-capability writes during `docker build` (`Invalid file 'setcap' for capability operation`). Instead, `internal/templates/entrypoint.sh` runs `setcap cap_net_bind_service+ep /usr/bin/socat` as root in its startup block before dropping to the construct user (idempotent + best-effort). The file cap still needs the cap in the bounding set, hence `cap_add` too — both required.
- Platform caveat: macOS host-gateway routes to host `127.0.0.1` (reaches loopback-bound dev servers). Linux host-gateway is the bridge IP — host services must bind `0.0.0.0`/bridge, not `127.0.0.1`-only.
- `localhost` itself is NOT remapped (would shadow `127.0.0.1 localhost` or break in-container loopback services). For host `localhost` services, the relay on port 80/443 covers `http://localhost`/`https://localhost`; for other host-loopback use cases prefer `host.docker.internal`.

## MicroVM Daemon (msb backend)

- Daemon flock: `internal/runtime/daemon_lock.go` (`acquireDaemonLock`). Any code that stops, recreates, or makes count-based decisions about the msb daemon must hold the flock while reading `LiveSessionCount()` AND acting (`internal/runtime/idle_watch.go` `StopMsbDaemonBestEffort` is the reference pattern). Count reads outside the lock race concurrent watchers and fresh `EnsureMsbDaemon` calls. The 250ms "Waiting for another construct invocation" notice measures the acquisition wait only; disarm fires on acquire, never on release.
- Daemon recreate labels: the daemon is stamped with `construct.daemon.*` labels (`mounts_hash`, `skills_hash`, `sudo`, `image_digest`) by `BuildMsbRunSpec`; `msbDaemonNeedsRecreate` (`internal/runtime/backend_msb_run.go`) compares them against current config to decide recreate-with-reason. A new daemon-affecting runtime config knob MUST add its label + recreate check, or toggling it on a running daemon stays invisible until manual recreate (the skills_hash gap shipped exactly this way and needed a review round to catch). The `image_digest` label recreates a daemon whose sandbox predates a republished construct-box; the digest is read post-`EnsureImage` at every decision so a fresh pull takes effect on the next run.
- Fork capture rung order is load-bearing (`captureForkSnapshotLadder`): Full+GuestFlushRequired, Full+GuestFlushAuto, then disk-only. A full capture serializes virtiofs device state and aborts on any guest-tracked inode the host deleted mid-session (staging teardown, workspace churn), and neither flush rung changes that; the disk-only rung cannot fail that way and is the only artifact the fork's `SnapshotDiskOnly` restore consumes. Removing it as "redundant" re-exposes the fallthrough to a full cold recreate with reinstalls.
- Mounts: configured roots (`daemon.mount_paths`) + learned roots (auto-learned inside `$HOME` with no prompt; outside `$HOME` an interactive prompt whose NO persists a decline; sensitive home trees and `$HOME` itself always checkpoint; `requestLearnRoot` in `internal/runtime/roots_store.go`), LRU-capped by `daemon.max_learned_roots`, persisted in roots.json alongside per-folder `declined` and large-export `accepted` maps. All of it feeds ONE combined hash into `construct.daemon.mounts_hash` in BOTH layouts (multi-path configured set, single-path effective set via `effectiveWorkspaceRoots`). An uncovered cwd outside `$HOME` prompts interactively or fails headless (`ErrMsbDaemonWorkdirUnmapped`); a declined cwd always fails with `ErrMsbDaemonWorkdirDeclined`; subdirectories of a known root ride the parent mount.
- Image acquisition loop invariants (`internal/runtime/backend_msb.go`): msb caches a GHCR pull under the FULL registry ref (no tag aliasing), so `markImageForRebuild` (`internal/migration/migration.go`) must remove ALL ref forms via `removeMsbImageCache` — bare-name-only removal leaves the stale image bootable. `constructImageRefCandidates` is preference-ordered localhost/ → bare → ghcr and drives BOTH the boot ref (`MsbConstructImageRef`) and the daemon `image_digest` label (`msbCachedImageDigest`); localhost/ exists ONLY after a deliberate local build (sys image rebuild/init → `BuildImage` + `TransitionLocalConstructImageToMsb`, wired in `cmd/construct/main.go` for the microvm backend) and MUST stay first or a concurrently cached stale GHCR ref wins the boot. The digest drift check compares the GHCR ref's OWN cached digest (`msbImageDigest(PrepullImageRef)`) — scoping is load-bearing: a localhost/ build's digest never matches the CI image and a bare legacy ref has no registry counterpart, so comparing either "drifts" forever and re-pulls every run.
- Prepull: `internal/runtime/prepull.go` pulls `ghcr.io/estebanforge/construct-box:latest` detached, spawned only after an ACTUAL self-update (the "already on latest version" no-op returns before the spawn). The deterministic foreground path is `construct sys prepull`. Opt-out: `runtime.prepull_image = false`.
- Design, operations, and peer-review provenance: [docs/ARCHITECTURE-DESIGN.md](docs/ARCHITECTURE-DESIGN.md) section 4.1.

## Run-Path Output (stdout is the agent's)

Anything printed BEFORE or DURING agent execution must go to stderr (`ui.Info`, `ui.InfoLn`, `ui.InfoF` in `internal/ui`). Harnesses spawn agents in RPC modes that stream line-delimited JSON on stdout; any banner printed there corrupts the protocol stream. The interactive attach prompt in `engine.go` and explicit CLI output (`construct agents`, help screens) are the only intentional stdout on agent paths.

## Harness Path-Arg Staging

`internal/agent/arg_staging.go` stages orchestrator host path args into the construct home before any run path branches (`engine.Prepare`). When touching agent spawn behavior, keep these invariants: flags per agent live in `agentPathFlags`; staged files land under `.construct-staging/<run-id>` (0700); allowed roots are temp trees, the agent host config dir, and the caller cwd; values outside the roots stay untouched; `--session` values get a Teardown copy-back. Details: [docs/HARNESS-STAGING.md](docs/HARNESS-STAGING.md).

## Release Builds (cgo constraint)

The microsandbox SDK's FFI bridge is an untagged cgo file, so plain `GOOS`/`GOARCH` cross builds (cgo off) drop it and fail with "build constraints exclude all Go files" in `internal/ffi`. Release artifacts are built where a cgo toolchain exists (`.github/workflows/release.yml`): darwin on a macOS runner (clang `-arch` for amd64, native `lipo`), linux/amd64 native, linux/arm64 via `gcc-aarch64-linux-gnu`. Do not reintroduce a single-runner cross-compile matrix in CI; `make cross-compile` remains local-dev only and cannot produce release artifacts for foreign platforms.

The LOCAL release path cross-builds darwin from Linux via `make build-darwin-zig` (zig cc + macOS SDK at `~/.local/opt/macos-sdk/MacOSX.sdk`). Three SDK realities drive the flags: zig's Mach-O linker ignores `-isysroot`/`SDKROOT` for library search on Linux, so `-F`/`-L` paths ride in `CGO_LDFLAGS` while `CGO_CFLAGS` keeps `-isysroot` for headers; SDK 27 framework tbds (arm64e targets, flow-style yaml) crash zig's tbd parser, so linking uses pre-converted stub trees (`aarch64-shims/`, `x86_64-shims/`, generated by Baluard's `macos-aarch64-tbd-convert.rb` into one merged exports entry per binary; the x86_64 set is the same output with the target string swapped since symbol ABIs match); and the msb dylib pair is embedded data that dlopens at runtime, so darwin/amd64 (no upstream pair) builds fine without it. Sign + notarize after the build with `make release-sign RELEASE_SIGN=1` + `make notarize-release RELEASE_NOTARIZE=1`. The generated x86_64-shims dir lives next to the SDK, not inside it.

## macOS Signing & Notarization (local release pipeline)

- Release layout: zips only (`construct-cli-macos-universal.zip`, versioned per-arch darwin/linux zips, unversioned `construct-cli-linux-*.zip`, `checksums.txt`). `construct-cli-macos-universal.zip` is the Apple-notary-submitted artifact; shipped bytes are the submitted bytes (the notary ticket binds to the binary hash, bare executables cannot be stapled, Gatekeeper validates Developer ID downloads online).
- Keys live in the shared folder `~/Dev/Sign-Keys-Certs/xyz-actitud/` (`developer-id-application.p12`, `p12-password`, `asc-api-key.json`), never in the repo; every personal CLI repo signs from this same folder. Signing identifier is `xyz.actitud.construct`, team `CHA7PJT9X2`; cert expires 2028-01-07.
- Local flow: `make release-sign RELEASE_SIGN=1` (rcodesign per-arch: hardened runtime + `scripts/entitlements.plist` for the embedded msb dylib) then `make notarize-release RELEASE_NOTARIZE=1` (llvm-lipo merge, re-sign fat, zip, notary-submit, checksums). Darwin hosts still use the codesign branch inside `make release-sign`.
- rcodesign traps: p12 must be exported with `openssl pkcs12 -export -legacy` (OpenSSL 3 default AES p12 fails to decrypt); `--p12-password-file` reads raw bytes, no trailing newline; rcodesign has no request retry, so every call sits in a retry loop (the host's IPv6 route to Akamai flaps; `/etc/gai.conf` on zenless prefers IPv4). Apple rejects bare Mach-O submissions and typically needs minutes-to-hours for a brand-new team's first notarizations.

## Image Publish (decoupled from releases)

The image pipeline uses a two-tier architecture:
- **Tier 1 (`construct-base`)**: Debian system packages, dev tools, NodeSource Node 24, Mise, Bun, ASDF, and system libraries. Built and published to `ghcr.io/estebanforge/construct-base:latest` via `.github/workflows/base-image.yml` (monthly schedule or manual dispatch).
- **Tier 2 (`construct-box`)**: Derived from `construct-base`, baking agent binaries (Claude Code, AgY, OpenCode, Codex, Pi, PiG, Amp, Goose, Droid, Obscura), default npm tools (Copilot, agent-browser, etc.), and entrypoint scripts. Built and published to `ghcr.io/estebanforge/construct-box:latest` via `.github/workflows/image.yml` (`workflow_dispatch`, optional `version` input pins `ghcr.io/estebanforge/construct-box:<version>` alongside `:latest`).
The CLI always pulls `construct-box:latest` (no version coupling). Multi-arch (amd64 + arm64 via QEMU) with GitHub Actions cache scoped per tier (`scope=construct-base` and `scope=construct-box`). Dispatches are serialized by concurrency groups. When changes affect Tier 1 (`construct-base`), dispatch `base-image.yml` first, then `image.yml`.

## Egress Sentinel Proxy & Network Policy
- Host-side authenticated CONNECT proxy (`internal/proxy`): runs per session on the host with session-token auth (`Proxy-Authorization: Basic`). Real provider keys never cross into the guest; guest gets shape-mimicking sentinels swapped by the proxy on outbound HTTPS CONNECT requests (`swapHeaders`). Outbound requests with unswapped real keys are aborted (`LEAK_DROP`).
- Domain fronting guard: CONNECT target host == TLS SNI == HTTP Host header. Mismatches abort immediately (`FRONTING_DROP`).
- Invariant 7 (DNS rebinding guard): The proxy resolves every hostname itself and refuses loopback, private, and CGNAT destinations unless a rule names the target explicitly.
- Network policy tiers: `allowlist` (default, with built-in ecosystem presets for npm, pypi, crates, go, github, apt), `open`, `internet`, and `none`. Diagnostics: `construct sys network explain <host[:port]>` and `construct sys network log`.
- Non-HTTP TCP egress: `[network] allowed_tcp = []` permits specific `host:port` pairs (databases, caches, queues). Destinations matching `IsRawTCP` bypass TLS MITM and pipe raw TCP bytes (`ALLOW_TCP`).

## Modular Toolchains & Caching
- Dynamic detection: `internal/toolchains` inspects project markers (e.g. `go.mod`, `Cargo.toml`, `package.json`, `requirements.txt`, etc.) and determines required language runtimes.
- On-demand OCI fetcher: toolchains are fetched from GHCR (`ghcr.io/estebanforge/construct-toolchains/<name>:latest`) as multi-arch tar archives and unpacked into `~/.cache/construct/toolchains/<name>/<arch>`.
- In-guest execution: cached toolchain directories are mounted at `/opt/toolchains/<name>` and prefixed onto the guest `PATH`.

## Host Git Protection & Ephemeral Clones
- Host repository hardening (`internal/gitprotect`): host `.git` directories are protected with OS immutable attributes (`chattr +i` on Linux, `chflags uchg` on macOS) before agent launch and restored upon exit.
- Guest `.git` masking: guest workspace mounts mask `.git` using read-only stubs to prevent rogue agent modifications to history or hooks.
- Ephemeral clone execution (`internal/gitclone`): `--clone` flag creates an isolated, disposable git clone/worktree in a temporary directory. Changes are automatically bundled into a verifiable git bundle (`construct-patch-<id>.bundle`) in the caller workspace upon exit.

## Version Bumping
- **NEVER** modify the `VERSION` file - it's managed by GitHub Actions
- **NEVER** modify the `VERSION-BETA` file manually - it's managed by GitHub Actions for prereleases
- The release workflow is MANUAL-ONLY (`.github/workflows/release.yml`, `workflow_dispatch` with a `tag` input). A `chore(release)` commit or a pushed tag alone ships nothing: push main, push the tag (the notes job resolves the previous tag from it), then dispatch `gh workflow run release.yml -f tag=<version>`. The workflow builds the artifacts, cuts the release, bumps VERSION on main, and triggers the homebrew-tap update
- When asked to bump version: update `internal/constants/constants.go` only
- When asked to add CHANGELOG entry: add new section with current version from constants.go
- `VERSION` is updated by release workflow for stable tags (e.g. `1.17.9`)
- `VERSION-BETA` is updated by release workflow for prerelease tags (e.g. `1.17.10-beta.1`)
- Version strings and release tags are plain semver/prerelease values with **no** `v` prefix (use `1.4.0-beta.3`, never `v1.4.0-beta.3`)
- Keep `internal/constants/constants.go` version exactly aligned with the tag being released (stable or prerelease), or `make release` fails `check-version`
- Stable users track `VERSION`; beta users track `VERSION-BETA` when `runtime.update_channel = "beta"`

## Adding/Removing CLI Agents

### Adding an Agent
1. Add package to `internal/templates/packages.toml` under the correct section (`[apt]`, `[mise]`, `[bun]`, `[npm]`, `[pip]`, `[cargo]`, or `[gems]`; the former `[brew]` tier is gone — see docs/BREW-EXIT.md).
2. Register agent mount in `internal/agent/agent.go` (Name, Slug, ConfigPath).
3. Register AGENTS.md rules path in `internal/sys/memories.go` and update `internal/sys/memories_test.go` (bump count + add assertion).
4. Add slug to the available agents list in `internal/ui/help.go`.
5. Add slug to post-update verification loop in `internal/templates/update-all.sh`.
6. Add slug to post-install verification loop in `internal/config/packages.go` (`GenerateInstallScript`).
7. Update docs:
   - `README.md` — "Available AGENTS" list + yolo_agents comment.
   - `docs/ARCHITECTURE-DESIGN.md` — Section 5 agent list.
   - `AGENTS.md` — Agent Additions Log (below).
8. If the agent needs setup commands, add them in `[post_install].commands` in `internal/templates/packages.toml`.
9. If the agent is BAKED into the image (Dockerfile core-agent layer), add its stale bind-copy paths to the migration table in `GenerateInstallScript` (`internal/config/packages.go`) and increment `bakeMigrationVersion` so existing homes sweep once more.
10. If the agent requires first-run setup that should not be automated, gate the run in `internal/agent/runner.go` and use a marker file under Construct home (e.g., `~/.config/<agent>/.construct_configured`) to prompt once and record completion.

### Removing an Agent
Reverse the steps above: remove the package from `packages.toml`, unregister from `agent.go`, remove from `memories.go` + test, remove from `help.go`, remove from both verification loops (`update-all.sh` and `packages.go`), and remove from docs (`README.md`, `ARCHITECTURE-DESIGN.md`). Add a removal note to the Agent Additions Log.

## Agent Additions Log
- Kilo Code CLI
  - Command: `npm install -g @kilocode/cli` (run as `kilocode`)
  - Rules path: `~/.kilocode/rules/AGENTS.md`
  - Files updated: `internal/templates/packages.toml`, `internal/agent/agent.go`, `internal/sys/memories.go`, `internal/sys/memories_test.go`, `internal/ui/help.go`, `README.md`
- Crush CLI
  - Command: `npm install -g @charmland/crush` (run as `crush`)
  - Rules path: `~/.config/crush/AGENTS.md`
  - Files updated: `internal/templates/packages.toml`, `internal/agent/agent.go`, `internal/sys/memories.go`, `internal/sys/memories_test.go`, `internal/ui/help.go`, `internal/templates/update-all.sh`, `internal/config/packages.go`, `internal/agent/runner.go`, `internal/templates/config.toml`, `README.md`, `docs/ARCHITECTURE-DESIGN.md`
- Antigravity CLI (replaced Gemini CLI)
  - Command: `curl -fsSL https://antigravity.google/cli/install.sh | bash` (run as `agy`)
  - Rules path: `~/.antigravity/AGENTS.md`
  - Binary: `~/.local/bin/agy`
  - Install method: curl (not npm)
  - Files updated: All Go source files (agent, sys, constants, env, config, runtime, engine, help, shell, packages, tests), all shell templates (entrypoint, update-all, agent-patch, config.toml, clipper, packages.toml), all docs (README, AGENTS, ARCHITECTURE-DESIGN, CONFIGURATION, CLIPBOARD, TODO, PROVIDERS), .gitignore
  - Removed: `patch_gemini_paste_wrapper()` function from agent-patch.sh (~220 lines), GEMINI.md symlink from entrypoint.sh, `@google/gemini-cli` from packages.toml npm section, `gemini-cli-main` and `.gemini-clipboard` from .gitignore
  - Renamed: `GEMINI_API_KEY` → `ANTIGRAVITY_API_KEY` throughout
- Pig (Go port of Pi)
  - Command: `curl -fsSL https://pi-in-go.dev/install.sh | PIG_INSTALL_DIR=/usr/local/bin sh`
  - Rules path: `~/.pig/agent/AGENTS.md`
  - Config root: `~/.pig` (PIG_HOME/XDG override honored by pig itself; container user has no XDG_CONFIG_HOME, so the default stands)
  - Baked in image at /usr/local/bin/pig, installer fetched from raw.githubusercontent.com (MichaelKinsy/PiG) with PIG_VERSION pinned: pi-in-go.dev 403s GitHub Actions runner egress for both the script and the version API; bump the pin on new pig releases; no home-tier copy has ever existed, so no bake-migration entry
  - Reads `~/.agents/skills` natively; fully separate from pi (`~/.pi` untouched)
  - Harness staging: same surface as pi minus `--mcp-config` (no MCP flag in pig 0.2.0)
  - Files updated: `internal/templates/Dockerfile`, `internal/agent/agent.go`, `internal/agent/arg_staging.go`, `internal/agent/integration_sync.go`, `internal/sys/memories.go`, `internal/sys/memories_test.go`, `internal/ui/help.go`, `internal/templates/update-all.sh`, `internal/config/packages.go`, `internal/templates/packages.toml` (comments), `internal/templates/entrypoint.sh` (auth.json seed), `internal/templates/config.toml` (yolo_agents list), `README.md`, `docs/AGENTS.md`, `docs/ARCHITECTURE-DESIGN.md`, `docs/HARNESS-STAGING.md`
  - Also fixed: pi was missing from `GetSupportedAgents` (`internal/sys/memories.go`); added `~/.pi/agent/AGENTS.md` alongside pig
  - Peer review (claude, isolated acpx): found `hostAgentConfigRoot` had no pig case (staging allowlist missed `~/.pig`, added `hostPigDir()` + regression test `TestAdaptArgsPigStagesSessionFromPigHome`) and entrypoint lacked the pig auth.json seed (added); yolo_agents supported-list comment was stale (updated)
