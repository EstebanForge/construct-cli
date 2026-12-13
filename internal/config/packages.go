package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// PackagesConfig represents the user-defined packages configuration.
type PackagesConfig struct {
	Apt         AptConfig         `toml:"apt"`
	Mise        MiseConfig        `toml:"mise"`
	Bun         BunConfig         `toml:"bun"`
	Cargo       CargoConfig       `toml:"cargo"`
	Npm         NpmConfig         `toml:"npm"`
	Pi          PiConfig          `toml:"pi"`
	Pip         PipConfig         `toml:"pip"`
	Gems        GemsConfig        `toml:"gems"`
	PostInstall PostInstallConfig `toml:"post_install"`
	Tools       ToolsConfig       `toml:"tools"`
}

// AptConfig holds APT package settings.
type AptConfig struct {
	Packages []string `toml:"packages"`
}

// MiseConfig holds mise tool settings (runtimes and GitHub-release
// binaries, mise syntax: "node@24", "github:owner/repo@v1.2.3").
type MiseConfig struct {
	Packages []string `toml:"packages"`
}

// BunConfig holds Bun package settings.
type BunConfig struct {
	Packages []string `toml:"packages"`
}

// CargoConfig holds Cargo package settings.
type CargoConfig struct {
	Packages []string `toml:"packages"`
}

// NpmConfig holds NPM package settings.
type NpmConfig struct {
	Packages    []string `toml:"packages"`
	PostInstall []string `toml:"post_install"`
}

// PipConfig holds PIP package settings.
type PipConfig struct {
	Packages []string `toml:"packages"`
}

// PiConfig holds Pi extension package sources. Unlike [npm] (which installs
// globally), Pi resolves extensions from its own local tree at
// ~/.pi/agent/npm. Sources use pi's install syntax: npm:name,
// git:github.com/user/repo, url, or a local path. The generated script drives
// `pi install`, which is idempotent and manages settings.json atomically.
type PiConfig struct {
	Packages []string `toml:"packages"`
}

// GemsConfig holds Ruby gem package settings.
type GemsConfig struct {
	Packages []string `toml:"packages"`
}

// PostInstallConfig holds post-install commands.
type PostInstallConfig struct {
	Commands []string `toml:"commands"`
}

// ToolsConfig holds specialized tool toggles.
type ToolsConfig struct {
	PhpBrew bool `toml:"phpbrew"`
	Nix     bool `toml:"nix"`
	Nvm     bool `toml:"nvm"`
	Vmr     bool `toml:"vmr"`
	Asdf    bool `toml:"asdf"`
	Mise    bool `toml:"mise"`
	Volta   bool `toml:"volta"`
	Bun     bool `toml:"bun"` // Deprecated: Bun is always installed.
}

// LoadPackages reads the packages.toml file.
func LoadPackages() (*PackagesConfig, error) {
	configPath := filepath.Join(GetConfigDir(), "packages.toml")

	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return &PackagesConfig{}, nil
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read packages.toml: %w", err)
	}

	var config PackagesConfig
	if err := toml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse packages.toml: %w", err)
	}

	return &config, nil
}

// SavePackages writes the packages config back to packages.toml.
func (c *PackagesConfig) SavePackages() error {
	configPath := filepath.Join(GetConfigDir(), "packages.toml")

	data, err := toml.Marshal(c)
	if err != nil {
		return fmt.Errorf("failed to marshal packages config: %w", err)
	}

	if err := os.WriteFile(configPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write packages.toml: %w", err)
	}

	return nil
}

// bakeMigrationVersion identifies the baked-tool set this CLI ships. Bump
// when the image's baked set grows so existing homes sweep once more (the
// marker filename embeds it).
const bakeMigrationVersion = 3

// bakedCopy describes one baked agent's stale pre-bake bind copies.
type bakedCopy struct {
	binName  string
	paths    []string // home-relative
	keepWhen func(*PackagesConfig) bool
}

// bakedMigrationTable returns the stale-copy sweep table for cfg. Shared by
// GenerateInstallScript (guest sweep) and StaleBakedCopyPaths (host-side
// doctor detection), so both sides always agree on what is stale.
func bakedMigrationTable() []bakedCopy {
	return []bakedCopy{
		{binName: "claude", paths: []string{".local/bin/claude"},
			keepWhen: func(c *PackagesConfig) bool { return containsSubstr(c.PostInstall.Commands, "claude.ai/install.sh") }},
		{binName: "codex", paths: []string{".npm-global/bin/codex", ".npm-global/lib/node_modules/@openai/codex"},
			keepWhen: func(c *PackagesConfig) bool { return containsNpmPackage(c.Npm.Packages, "@openai/codex") }},
		{binName: "agy", paths: []string{".local/bin/agy"},
			keepWhen: func(c *PackagesConfig) bool {
				return containsSubstr(c.PostInstall.Commands, "antigravity.google/cli/install.sh")
			}},
		{binName: "pi", paths: []string{".npm-global/bin/pi", ".npm-global/lib/node_modules/@earendil-works/pi-coding-agent"},
			keepWhen: func(c *PackagesConfig) bool {
				return containsNpmPackage(c.Npm.Packages, "@earendil-works/pi-coding-agent")
			}},
		{binName: "opencode", paths: []string{".opencode/bin/opencode"},
			keepWhen: func(c *PackagesConfig) bool { return containsSubstr(c.PostInstall.Commands, "opencode.ai/install") }},
		{binName: "amp", paths: []string{".local/bin/amp", ".amp/bin/amp"},
			keepWhen: func(c *PackagesConfig) bool { return containsSubstr(c.PostInstall.Commands, "ampcode.com/install.sh") }},
		{binName: "goose", paths: []string{".local/bin/goose"},
			keepWhen: func(c *PackagesConfig) bool { return containsSubstr(c.PostInstall.Commands, "download_cli.sh") }},
		{binName: "droid", paths: []string{".local/bin/droid"},
			keepWhen: func(c *PackagesConfig) bool { return containsSubstr(c.PostInstall.Commands, "factory.ai/cli") }},
		{binName: "obscura", paths: []string{".local/bin/obscura", ".local/bin/obscura-worker"},
			keepWhen: func(c *PackagesConfig) bool { return containsSubstr(c.PostInstall.Commands, "obscura") }},
		{binName: "copilot", paths: []string{".npm-global/bin/copilot", ".npm-global/lib/node_modules/@github/copilot"},
			keepWhen: func(c *PackagesConfig) bool { return containsNpmPackage(c.Npm.Packages, "@github/copilot") }},
		{binName: "agent-browser", paths: []string{".local/bin/agent-browser", ".npm-global/bin/agent-browser", ".npm-global/lib/node_modules/agent-browser"},
			keepWhen: func(c *PackagesConfig) bool { return containsNpmPackage(c.Npm.Packages, "agent-browser") }},
	}
}

// StaleBakedCopyPaths returns the home-relative bind paths the bake
// migration would remove for cfg — tools NOT re-declared in packages.toml
// (declared tools are deliberate overrides and are kept). Exported for
// `construct sys doctor` to detect and clean stale homes host-side.
func StaleBakedCopyPaths(c *PackagesConfig) []string {
	if c == nil {
		c = &PackagesConfig{}
	}
	var out []string
	for _, m := range bakedMigrationTable() {
		if m.keepWhen(c) {
			continue
		}
		out = append(out, m.paths...)
	}
	return out
}

// containsSubstr reports whether any non-comment entry of list contains
// needle as a substring (post_install commands are full pipelines, e.g.
// `curl -fsSL https://claude.ai/install.sh | bash`).
func containsSubstr(list []string, needle string) bool {
	for _, item := range list {
		trimmed := strings.TrimSpace(item)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(item, needle) {
			return true
		}
	}
	return false
}

// containsNpmPackage matches an npm declaration exactly or with a version/
// tag suffix ("@openai/codex" matches "@openai/codex" and "@openai/codex@latest").
func containsNpmPackage(list []string, pkg string) bool {
	for _, item := range list {
		trimmed := strings.TrimSpace(item)
		if trimmed == pkg || strings.HasPrefix(trimmed, pkg+"@") {
			return true
		}
	}
	return false
}

// GenerateInstallScript generates a bash script to install configured packages.
func (c *PackagesConfig) GenerateInstallScript() string {
	var b strings.Builder
	b.WriteString("#!/bin/bash\n# Generated by Construct CLI - DO NOT EDIT\n\nset -e\n\n")

	// Clear patching marker to ensure re-patching after installs
	b.WriteString("rm -f \"$HOME/.construct_patched\"\n\n")

	// Sudo helper: detect if we need sudo and if it's functional
	b.WriteString("# Sudo detection: skip if root, test if sudo works, otherwise skip privileged ops\n")
	b.WriteString("SUDO_AVAILABLE=1\n")
	b.WriteString("if [ \"$(id -u)\" = \"0\" ]; then\n")
	b.WriteString("    SUDO=\"\"\n")
	b.WriteString("elif sudo -n apt-get --version &>/dev/null; then\n")
	b.WriteString("    SUDO=\"sudo\"\n")
	b.WriteString("else\n")
	b.WriteString("    echo '⚠️  sudo not available or not configured - skipping privileged package operations'\n")
	b.WriteString("    SUDO_AVAILABLE=0\n")
	b.WriteString("fi\n\n")

	// Diagnostics (helps troubleshoot UID/GID, PATH and package manager issues)
	b.WriteString("echo '=== Construct setup diagnostics ==='\n")
	b.WriteString("echo \"Timestamp (UTC): $(date -u +%Y-%m-%dT%H:%M:%SZ)\"\n")
	b.WriteString("echo \"User IDs: uid=$(id -u) gid=$(id -g)\"\n")
	b.WriteString("echo \"User names: user=$(id -un 2>/dev/null || echo unknown) group=$(id -gn 2>/dev/null || echo unknown)\"\n")
	b.WriteString("echo \"HOME: $HOME\"\n")
	b.WriteString("echo \"SHELL: ${SHELL:-unknown}\"\n")
	b.WriteString("echo \"PATH: $PATH\"\n")
	b.WriteString("if command -v mise &> /dev/null; then\n")
	b.WriteString("    echo \"mise: $(mise --version 2>/dev/null | head -1)\"\n")
	b.WriteString("else\n")
	b.WriteString("    echo \"mise: not found\"\n")
	b.WriteString("fi\n")
	b.WriteString("if command -v npm &> /dev/null; then\n")
	b.WriteString("    echo \"npm: $(command -v npm)\"\n")
	b.WriteString("    npm --version || true\n")
	b.WriteString("else\n")
	b.WriteString("    echo \"npm: not found\"\n")
	b.WriteString("fi\n")
	b.WriteString("echo '=================================='\n\n")

	// System packages (apt tier), the vendor-repo tools (gh, dart, nodejs),
	// the go tarball, and the mise github: tier are BAKED into the image
	// (Dockerfile, docs/BREW-EXIT.md). The installer manages ONLY
	// packages.toml-defined items.

	// Configure npm before global installs to avoid EACCES on /usr/local with non-root UIDs
	b.WriteString("echo 'Configuring npm global prefix...'\n")
	b.WriteString("if command -v npm &> /dev/null; then\n")
	b.WriteString("    mkdir -p \"$HOME/.npm-global\"\n")
	b.WriteString("    npm config set prefix \"$HOME/.npm-global\" || echo \"⚠️ Failed to set npm prefix\"\n")
	b.WriteString("    export PATH=\"$HOME/.npm-global/bin:$PATH\"\n")
	b.WriteString("    echo \"npm global prefix: $(npm config get prefix 2>/dev/null || echo unknown)\"\n")
	b.WriteString("else\n")
	b.WriteString("    echo \"⚠️ npm not found; skipping npm prefix configuration\"\n")
	b.WriteString("fi\n\n")

	// Baked-baseline migration (one-shot, version-gated): remove stale
	// pre-bake bind copies of tools now baked at /usr/local/bin (see
	// docs/TODO.md "Image Layering"). packages.toml-declared overrides are
	// kept; agent config directories are never touched. Runs BEFORE the
	// user-section installs so an override reinstalls a fresh bind copy.
	b.WriteString("# Baked-baseline migration (one-shot, version-gated): remove stale\n")
	b.WriteString("# pre-bake bind copies of tools now baked at /usr/local/bin.\n")
	b.WriteString("# packages.toml overrides are kept; config dirs are never touched.\n")
	fmt.Fprintf(&b, "BAKE_MIGRATION_MARKER=\"$HOME/.local/.construct_bake_migration_v%d\"\n", bakeMigrationVersion)
	b.WriteString("if [ ! -f \"$BAKE_MIGRATION_MARKER\" ]; then\n")
	b.WriteString("    echo 'Migrating home to the baked-baseline layout...'\n")
	b.WriteString("    removed=\"\"\n")
	b.WriteString("    remove_baked_copy() {\n")
	b.WriteString("        if [ -e \"$1\" ] || [ -L \"$1\" ]; then\n")
	b.WriteString("            if rm -rf \"$1\"; then\n")
	b.WriteString("                removed=\"$removed $1\"\n")
	b.WriteString("            else\n")
	b.WriteString("                echo \"⚠️ Failed to remove stale copy: $1\" >&2\n")
	b.WriteString("            fi\n")
	b.WriteString("        fi\n")
	b.WriteString("    }\n")
	for _, m := range bakedMigrationTable() {
		if m.keepWhen(c) {
			b.WriteString("    echo '  " + m.binName + ": kept (declared in packages.toml)'\n")
			continue
		}
		for _, p := range m.paths {
			b.WriteString("    remove_baked_copy \"$HOME/" + p + "\"\n")
		}
	}
	b.WriteString("    if [ -n \"$removed\" ]; then\n")
	b.WriteString("        echo \"  Removed stale pre-bake copies:$removed\"\n")
	b.WriteString("        echo \"  These tools now come from the image at /usr/local/bin.\"\n")
	b.WriteString("    else\n")
	b.WriteString("        echo '  No stale pre-bake copies found.'\n")
	b.WriteString("    fi\n")
	b.WriteString("    mkdir -p \"$HOME/.local\"\n")
	b.WriteString("    touch \"$BAKE_MIGRATION_MARKER\"\n")
	b.WriteString("fi\n\n")

	b.WriteString("echo 'Installing Bun...'\n")
	b.WriteString("export BUN_INSTALL=\"$HOME/.bun\"\n")
	b.WriteString("export PATH=\"$BUN_INSTALL/bin:$PATH\"\n")
	b.WriteString("if command -v bun &> /dev/null; then\n")
	b.WriteString("    echo \"Bun already installed; skipping.\"\n")
	b.WriteString("else\n")
	b.WriteString("    curl -fsSL https://bun.sh/install | bash\n")
	b.WriteString("fi\n\n")

	// Amp CLI is an optional agent (packages.toml [post_install]); baked
	// agents (claude/codex/agy/pi/opencode) come from the image.

	// Specialized Tools (Priority)
	if c.Tools.PhpBrew {
		b.WriteString("echo 'Installing PHPBrew...'\n")
		b.WriteString("mkdir -p $HOME/.local/bin\n")
		b.WriteString("curl -L -O https://github.com/phpbrew/phpbrew/releases/latest/download/phpbrew.phar\n")
		b.WriteString("chmod +x phpbrew.phar\n")
		b.WriteString("mv phpbrew.phar $HOME/.local/bin/phpbrew\n")
		b.WriteString("phpbrew init\n")
		b.WriteString("phpbrew lookup-prefix debian\n\n")
	}

	if c.Tools.Nix {
		b.WriteString("echo 'Installing Nix...'\n")
		b.WriteString("sh <(curl --proto '=https' --tlsv1.2 -L https://nixos.org/nix/install) --no-daemon\n\n")
	}

	if c.Tools.Nvm {
		b.WriteString("echo 'Installing NVM...'\n")
		b.WriteString("curl -o- https://raw.githubusercontent.com/nvm-sh/nvm/v0.40.3/install.sh | bash\n\n")
	}

	if c.Tools.Vmr {
		b.WriteString("echo 'Installing VMR...'\n")
		b.WriteString("curl --proto '=https' --tlsv1.2 -sSf https://scripts.vmr.dpdns.org | sh\n\n")
	}

	if c.Tools.Asdf {
		b.WriteString("echo 'Ensuring asdf...'\n")
		b.WriteString("if command -v asdf &> /dev/null; then\n")
		b.WriteString("    echo \"asdf is baked into the image; skipping.\"\n")
		b.WriteString("else\n")
		b.WriteString("    git clone --depth 1 https://github.com/asdf-vm/asdf.git \"$HOME/.asdf\" || echo \"⚠️ Failed to install asdf\"\n")
		b.WriteString("fi\n\n")
	}

	if c.Tools.Mise {
		b.WriteString("echo 'Ensuring mise...'\n")
		b.WriteString("if command -v mise &> /dev/null; then\n")
		b.WriteString("    echo \"mise is baked into the image; skipping.\"\n")
		b.WriteString("else\n")
		b.WriteString("    curl https://mise.run | sh\n")
		b.WriteString("fi\n\n")
	}

	if c.Tools.Volta {
		b.WriteString("echo 'Installing Volta...'\n")
		b.WriteString("curl https://get.volta.sh | bash -s -- --skip-setup\n\n")
	}

	// APT (only if sudo available)
	if len(c.Apt.Packages) > 0 {
		b.WriteString("if [ \"$SUDO_AVAILABLE\" = \"1\" ]; then\n")
		b.WriteString("    echo 'Installing APT packages...'\n")
		b.WriteString("    $SUDO apt-get update\n")
		b.WriteString("    $SUDO apt-get install -y ")
		for _, pkg := range c.Apt.Packages {
			b.WriteString(pkg + " ")
		}
		b.WriteString("\n")
		// The apt cache dir is bind-mounted to the host; autoclean drops .deb
		// versions apt can no longer download, bounding host-side growth.
		// best-effort: a failed autoclean must not abort the install script
		b.WriteString("    $SUDO apt-get autoclean -y || true\n")
		b.WriteString("fi\n\n")
	}

	// Mise (replaces the former [brew] tier; brew exited 2026-09-22)
	if len(c.Mise.Packages) > 0 {
		b.WriteString("echo 'Installing mise tools...'\n")
		b.WriteString("if command -v mise &> /dev/null; then\n")
		for _, pkg := range c.Mise.Packages {
			b.WriteString("    if ! mise use -g \"" + pkg + "\" --yes; then\n")
			b.WriteString("        echo \"⚠️ Failed to install " + pkg + "\"\n")
			b.WriteString("    fi\n")
		}
		b.WriteString("else\n")
		b.WriteString("    echo \"⚠️ mise not found; skipping mise tools\"\n")
		b.WriteString("fi\n")
		b.WriteString("\n")
	}

	// Cargo
	if len(c.Cargo.Packages) > 0 {
		b.WriteString("echo 'Installing Cargo packages...'\n")
		b.WriteString("# Ensure cargo is in PATH\n")
		b.WriteString("if command -v cargo &> /dev/null; then\n")
		for _, pkg := range c.Cargo.Packages {
			b.WriteString("    cargo install " + pkg + " || echo \"⚠️ Failed to install " + pkg + "\"\n")
		}
		b.WriteString("else\n")
		b.WriteString("    echo \"⚠️ Cargo not found; skipping Rust packages\"\n")
		b.WriteString("fi\n\n")
	}

	// Bun
	if len(c.Bun.Packages) > 0 {
		b.WriteString("echo 'Installing Bun packages...'\n")
		b.WriteString("if command -v bun &> /dev/null; then\n")
		for _, pkg := range c.Bun.Packages {
			b.WriteString("    bun install -g " + pkg + " || echo \"⚠️ Failed to install " + pkg + "\"\n")
		}
		b.WriteString("else\n")
		b.WriteString("    echo \"⚠️ Bun not found; skipping Bun packages\"\n")
		b.WriteString("fi\n\n")
	}

	// NPM
	if len(c.Npm.Packages) > 0 {
		b.WriteString("echo 'Installing NPM packages...'\n")
		for _, pkg := range c.Npm.Packages {
			// Existence guard: forced reinstall passes must skip the network
			// or the install-phase budget blows out (lab-matrix asserts <5s).
			// An explicit (non-latest) pin also compares against the installed
			// package.json version, so bumping the pin reinstalls instead of
			// silently keeping whatever landed first.
			pkgDir := pkg
			pinned := ""
			if i := strings.LastIndex(pkg, "@"); i > 0 {
				pkgDir = pkg[:i]
				pinned = pkg[i+1:]
				if pinned == "latest" {
					pinned = ""
				}
			}
			modDir := "$HOME/.npm-global/lib/node_modules/" + pkgDir
			b.WriteString("if [ -d \"" + modDir + "\" ]")
			if pinned != "" {
				b.WriteString(" && [ \"$(node -p \"require('" + modDir + "/package.json').version\" 2>/dev/null)\" = \"" + pinned + "\" ]")
			}
			b.WriteString("; then\n")
			b.WriteString("    echo 'npm: " + pkgDir + " already installed; skipping'\n")
			b.WriteString("else\n")
			b.WriteString("    npm install -g " + pkg + " || echo \"⚠️ Failed to install " + pkg + "\"\n")
			b.WriteString("fi\n")
		}
		b.WriteString("\n\n")
	}
	if len(c.Npm.PostInstall) > 0 {
		b.WriteString("echo 'Running NPM post-install commands...'\n")
		b.WriteString("export NPM_CONFIG_YES=true\n")
		for _, cmd := range c.Npm.PostInstall {
			b.WriteString(cmd + "\n")
		}
		b.WriteString("\n")
	}

	// Pi extensions (via pi's own installer; manages ~/.pi state atomically).
	// Runs after [npm] so `pi` exists on PATH. pi install is idempotent.
	if len(c.Pi.Packages) > 0 {
		b.WriteString("echo 'Installing Pi extension packages...'\n")
		b.WriteString("if command -v pi &> /dev/null; then\n")
		for _, pkg := range c.Pi.Packages {
			b.WriteString("    pi install " + pkg + " || echo \"⚠️ Failed to install Pi package: " + pkg + "\"\n")
		}
		b.WriteString("else\n")
		b.WriteString("    echo \"⚠️ pi not found; skipping Pi packages\"\n")
		b.WriteString("fi\n\n")
	}

	// PIP (using pipx for PEP 668 compliance)
	if len(c.Pip.Packages) > 0 {
		b.WriteString("echo 'Installing PIP packages via pipx...'\n")
		b.WriteString("# Ensure pipx PATH is configured\n")
		b.WriteString("export PATH=\"$HOME/.local/bin:$PATH\"\n")
		b.WriteString("if command -v pipx &> /dev/null; then\n")
		for _, pkg := range c.Pip.Packages {
			b.WriteString("    pipx install " + pkg + " || echo \"⚠️ Failed to install " + pkg + "\"\n")
		}
		b.WriteString("else\n")
		b.WriteString("    echo \"⚠️ pipx not found; skipping Python packages\"\n")
		b.WriteString("fi\n\n")
	}

	// Gems
	if len(c.Gems.Packages) > 0 {
		b.WriteString("echo 'Installing Ruby gems...'\n")
		b.WriteString("# Ensure gem is in PATH\n")
		b.WriteString("if command -v gem &> /dev/null; then\n")
		for _, pkg := range c.Gems.Packages {
			b.WriteString("    gem install " + pkg + " || echo \"⚠️ Failed to install " + pkg + "\"\n")
		}
		b.WriteString("else\n")
		b.WriteString("    echo \"⚠️ Gem not found; skipping Ruby packages\"\n")
		b.WriteString("fi\n\n")
	}

	// Post-install
	if len(c.PostInstall.Commands) > 0 {
		b.WriteString("echo 'Running post-install commands...'\n")
		b.WriteString("export NPM_CONFIG_YES=true\n")
		for _, cmd := range c.PostInstall.Commands {
			// Auto-migrate legacy or incompatible commands
			switch cmd {
			case "agent-browser install --with-deps":
				cmd = "if [ \"$(uname -m)\" = \"aarch64\" ] || [ \"$(uname -m)\" = \"arm64\" ]; then echo \"ℹ️ ARM64 detected: Configuring agent-browser to use system Chromium\"; mkdir -p ~/.local/bin; printf '#!/bin/bash\\nexec \"'\"$(npm config get prefix)\"'\"/bin/agent-browser --executable-path /usr/bin/chromium \"$@\"' > ~/.local/bin/agent-browser && chmod +x ~/.local/bin/agent-browser; else agent-browser install --with-deps; fi"
			case "if [ -x \"$HOME/.opencode/bin/opencode\" ]; then echo \"OpenCode already installed\"; else curl -fsSL https://opencode.ai/install | bash; fi":
				// opencode is baked at /usr/local/bin; an unconditional install
				// would drop a bind copy that shadows it.
				cmd = "if command -v opencode >/dev/null 2>&1; then echo 'opencode is baked into the image; skipping'; else curl -fsSL https://opencode.ai/install | bash; fi"
			}

			b.WriteString(cmd + " || echo \"⚠️ Post-install command failed: " + cmd + "\"\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("echo 'Post-install command verification...'\n")
	b.WriteString("missing_cmds=\"\"\n")
	b.WriteString("for cmd in claude amp copilot opencode qwen cline crush codex goose agy kilocode pi pig; do\n")
	b.WriteString("    if command -v \"$cmd\" &> /dev/null; then\n")
	b.WriteString("        cmd_path=$(command -v \"$cmd\")\n")
	b.WriteString("        echo \"  ✓ $cmd -> $cmd_path\"\n")
	b.WriteString("    else\n")
	b.WriteString("        echo \"  - $cmd not found in PATH\"\n")
	b.WriteString("        missing_cmds=\"$missing_cmds $cmd\"\n")
	b.WriteString("    fi\n")
	b.WriteString("done\n\n")
	b.WriteString("if [ -n \"$missing_cmds\" ]; then\n")
	b.WriteString("    echo \"⚠️ Missing commands after setup:$missing_cmds\"\n")
	b.WriteString("    echo \"   If these agents are expected, re-run: construct sys packages install\"\n")
	b.WriteString("fi\n\n")

	b.WriteString("echo 'User package installation completed successfully.'\n")
	return b.String()
}

// GenerateTopgradeConfig generates a topgrade.toml configuration based on enabled tools.
func (c *PackagesConfig) GenerateTopgradeConfig() string {
	var disabledSteps []string
	var ignoreFailures []string

	baseDisabled := []string{
		"firmware",
		"flatpak",
		"snap",
		"containers",
		"claude_code",
		"pi",
		"pnpm",
		"sdkman",
		"vagrant",
		"wsl",
		"lensfun",
		"vim",
		"emacs",
		"vscode",
		"atom",
		"git_repos",
		"gnome_shell_extensions",
		"rcm",
		"remotes",
		"restarts",
		"shell",
		"sparkle",
		"tmux",
		"toolbx",
	}
	disabledSteps = append(disabledSteps, baseDisabled...)

	if !c.Tools.Nix {
		disabledSteps = append(disabledSteps, "nix")
	}
	// Always disable topgrade's node step: npm update -g doesn't cross semver
	// boundaries, so we handle npm global upgrades in update-all.sh instead.
	disabledSteps = append(disabledSteps, "node")
	if !c.Tools.Asdf {
		disabledSteps = append(disabledSteps, "asdf")
	}
	if !c.Tools.Mise {
		disabledSteps = append(disabledSteps, "mise")
	} else {
		// mise may fail on transient GitHub API 403/rate-limit errors; don't fail the whole update run.
		ignoreFailures = append(ignoreFailures, "mise")
	}
	if !c.Tools.Volta {
		disabledSteps = append(disabledSteps, "volta_packages")
	}
	// Always disable pip3 (PEP 668 compliance), only enable pipx when pip packages exist
	disabledSteps = append(disabledSteps, "pip3")
	if len(c.Pip.Packages) == 0 {
		disabledSteps = append(disabledSteps, "pipx")
	}
	if len(c.Gems.Packages) == 0 {
		disabledSteps = append(disabledSteps, "gem")
	}

	var b strings.Builder
	b.WriteString("[misc]\n")
	b.WriteString("assume_yes = true\n")
	b.WriteString("no_retry = true\n")
	b.WriteString("no_self_update = true\n")
	b.WriteString("pre_sudo = true\n")
	b.WriteString("show_skipped = false\n")
	b.WriteString("display_time = true\n")
	if len(ignoreFailures) > 0 {
		b.WriteString("ignore_failures = [\n")
		for _, step := range ignoreFailures {
			fmt.Fprintf(&b, "    %q,\n", step)
		}
		b.WriteString("]\n")
	}
	b.WriteString("disable = [\n")
	for _, step := range disabledSteps {
		fmt.Fprintf(&b, "    %q,\n", step)
	}
	b.WriteString("]\n\n")

	b.WriteString("[npm]\n")
	b.WriteString("use_sudo = false\n\n")

	b.WriteString("[yarn]\n")
	b.WriteString("use_sudo = false\n\n")

	b.WriteString("[git]\n")
	b.WriteString("pull_predefined = false\n\n")

	b.WriteString("[composer]\n")
	b.WriteString("self_update = false\n\n")

	// Baked agents stay off topgrade: one updater per lane, and the
	// disable list may only carry keys valid in the pinned topgrade. pi
	// has its dedicated step in update-all.sh. The image chowns the agent
	// tier to construct, so in-guest self-updaters write their install
	// prefix in place instead of EACCESing on a root-owned /usr/local.
	// No [commands] section: user-tier command installs would drop
	// shadowing bind copies in front of the baked binaries.

	return b.String()
}
