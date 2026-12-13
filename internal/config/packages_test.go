package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestPackagesConfigParsing(t *testing.T) {
	testConfig := `
[apt]
packages = ["htop", "vim"]

[mise]
packages = ["github:mikefarah/yq@v4.53.6"]

[bun]
packages = ["zod"]

[npm]
packages = ["typescript"]

[post_install]
commands = ["agent-browser install --with-deps"]

[pip]
packages = ["black"]

[tools]
phpbrew = true
nix = true
nvm = true
vmr = false
asdf = true
mise = false
`

	var config PackagesConfig
	err := toml.Unmarshal([]byte(testConfig), &config)
	if err != nil {
		t.Fatalf("Failed to parse packages config: %v", err)
	}

	if len(config.Apt.Packages) != 2 || config.Apt.Packages[0] != "htop" {
		t.Errorf("Apt packages parsing failed")
	}
	if len(config.Mise.Packages) != 1 || config.Mise.Packages[0] != "github:mikefarah/yq@v4.53.6" {
		t.Errorf("Mise packages parsing failed")
	}
	if len(config.Bun.Packages) != 1 || config.Bun.Packages[0] != "zod" {
		t.Errorf("Bun packages parsing failed")
	}
	if config.Tools.PhpBrew != true || config.Tools.Vmr != false || config.Tools.Nix != true || config.Tools.Nvm != true {
		t.Errorf("Tools parsing failed")
	}
	if len(config.PostInstall.Commands) != 1 || config.PostInstall.Commands[0] != "agent-browser install --with-deps" {
		t.Errorf("Post_install parsing failed")
	}
}

func TestGenerateInstallScriptBakeMigration(t *testing.T) {
	// Default config sweeps baked tools' stale bind copies.
	script := (&PackagesConfig{}).GenerateInstallScript()

	if !strings.Contains(script, ".construct_bake_migration_v3") {
		t.Error("Script should be gated by the v3 bake-migration marker")
	}
	for _, want := range []string{
		`remove_baked_copy "$HOME/.local/bin/claude"`,
		`remove_baked_copy "$HOME/.npm-global/bin/codex"`,
		`remove_baked_copy "$HOME/.npm-global/lib/node_modules/@openai/codex"`,
		`remove_baked_copy "$HOME/.local/bin/agy"`,
		`remove_baked_copy "$HOME/.npm-global/bin/pi"`,
		`remove_baked_copy "$HOME/.npm-global/lib/node_modules/@earendil-works/pi-coding-agent"`,
		`remove_baked_copy "$HOME/.opencode/bin/opencode"`,
		`remove_baked_copy "$HOME/.local/bin/amp"`,
		`remove_baked_copy "$HOME/.local/bin/goose"`,
		`remove_baked_copy "$HOME/.local/bin/droid"`,
		`remove_baked_copy "$HOME/.local/bin/obscura"`,
		`remove_baked_copy "$HOME/.npm-global/bin/copilot"`,
		`remove_baked_copy "$HOME/.local/bin/agent-browser"`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("Script should sweep stale copy: %s", want)
		}
	}
	// Config directories must never be sweep targets.
	for _, forbidden := range []string{
		`remove_baked_copy "$HOME/.claude`,
		`remove_baked_copy "$HOME/.codex`,
		`remove_baked_copy "$HOME/.pi/`,
		`remove_baked_copy "$HOME/.antigravity`,
		`remove_baked_copy "$HOME/.config`,
	} {
		if strings.Contains(script, forbidden) {
			t.Errorf("Script must never sweep a config directory: %s", forbidden)
		}
	}

	// packages.toml-declared overrides survive: codex re-declared -> its
	// copies are kept while the other sweeps still run.
	override := &PackagesConfig{
		Npm: NpmConfig{Packages: []string{"@openai/codex@latest"}},
	}
	script = override.GenerateInstallScript()
	if strings.Contains(script, `remove_baked_copy "$HOME/.npm-global/bin/codex"`) {
		t.Error("Script must NOT sweep codex when packages.toml re-declares it (version tag included)")
	}
	if !strings.Contains(script, "codex: kept (declared in packages.toml)") {
		t.Error("Script should note the kept override")
	}
	if !strings.Contains(script, `remove_baked_copy "$HOME/.local/bin/claude"`) {
		t.Error("Script should still sweep undeclared tools")
	}

	// post_install overrides are substring-matched full command lines.
	claudeOverride := &PackagesConfig{
		PostInstall: PostInstallConfig{Commands: []string{
			"if [ -x \"$HOME/.local/bin/claude\" ]; then echo skip; else curl -fsSL https://claude.ai/install.sh | bash; fi",
		}},
	}
	script = claudeOverride.GenerateInstallScript()
	if strings.Contains(script, `remove_baked_copy "$HOME/.local/bin/claude"`) {
		t.Error("Script must NOT sweep claude when post_install re-declares it")
	}
	if !strings.Contains(script, "claude: kept (declared in packages.toml)") {
		t.Error("Script should note the kept claude override")
	}
}

func TestGenerateInstallScriptSudoDetection(t *testing.T) {
	// Apt packages force the privileged path through the user-section loop;
	// hardcoded system apt blocks were removed (baked into the image).
	config := &PackagesConfig{
		Apt: AptConfig{
			Packages: []string{"htop"},
		},
	}
	script := config.GenerateInstallScript()

	// Verify sudo detection block is present
	if !strings.Contains(script, "SUDO_AVAILABLE=1") {
		t.Error("Script should initialize SUDO_AVAILABLE variable")
	}
	if !strings.Contains(script, "if [ \"$(id -u)\" = \"0\" ]; then") {
		t.Error("Script should check if running as root")
	}
	if !strings.Contains(script, "elif sudo -n apt-get --version &>/dev/null; then") {
		t.Error("Script should test if sudo works non-interactively")
	}
	if !strings.Contains(script, "SUDO_AVAILABLE=0") {
		t.Error("Script should set SUDO_AVAILABLE=0 when sudo unavailable")
	}

	// Verify no hardcoded 'sudo apt-get' (should use $SUDO apt-get)
	if strings.Contains(script, "sudo apt-get") {
		t.Error("Script should not contain hardcoded 'sudo apt-get', should use '$SUDO apt-get'")
	}

	// Verify $SUDO variable is used for apt-get commands
	if !strings.Contains(script, "$SUDO apt-get") {
		t.Error("Script should use '$SUDO apt-get' for privileged operations")
	}

	// Verify SUDO_AVAILABLE check wraps critical packages
	if !strings.Contains(script, "if [ \"$SUDO_AVAILABLE\" = \"1\" ]; then") {
		t.Error("Script should check SUDO_AVAILABLE before running privileged operations")
	}
}

func TestGenerateInstallScriptWithAptPackages(t *testing.T) {
	config := &PackagesConfig{
		Apt: AptConfig{
			Packages: []string{"htop", "vim"},
		},
	}
	script := config.GenerateInstallScript()

	// Verify APT packages section uses SUDO_AVAILABLE check
	if !strings.Contains(script, "Installing APT packages") {
		t.Error("Script should contain APT packages section")
	}

	// Verify packages are included
	if !strings.Contains(script, "htop") || !strings.Contains(script, "vim") {
		t.Error("Script should contain specified APT packages")
	}

	// Verify no hardcoded sudo in APT section
	if strings.Contains(script, "sudo apt-get install -y htop") {
		t.Error("APT section should not use hardcoded sudo")
	}

	// Verify superseded .debs are pruned so the persistent apt cache mount
	// (host ~/.cache/construct-cli/apt) cannot grow without bound
	if !strings.Contains(script, "apt-get autoclean") {
		t.Error("APT section should run apt-get autoclean after installs")
	}
}

func TestGenerateInstallScriptContinuesOnMiseFailures(t *testing.T) {
	config := &PackagesConfig{
		Mise: MiseConfig{
			Packages: []string{"github:mikefarah/yq@v4.53.6", "rust@1.90.0"},
		},
		Bun: BunConfig{
			Packages: []string{"zod"},
		},
		Npm: NpmConfig{
			Packages: []string{"@github/copilot", "cline"},
		},
	}
	script := config.GenerateInstallScript()

	if !strings.Contains(script, "if ! mise use -g \"github:mikefarah/yq@v4.53.6\" --yes; then") {
		t.Error("Script should guard mise yq install failures")
	}
	if !strings.Contains(script, "if ! mise use -g \"rust@1.90.0\" --yes; then") {
		t.Error("Script should guard mise rust install failures")
	}
	if !strings.Contains(script, "if command -v mise &> /dev/null; then") {
		t.Error("Script should check for mise before mise installs")
	}
	if !strings.Contains(script, "if command -v bun &> /dev/null; then") {
		t.Error("Script should check for bun before bun installs")
	}
	if !strings.Contains(script, "bun install -g zod || echo") {
		t.Error("Script should install bun packages individually with failure guards")
	}

	if !strings.Contains(script, "npm install -g @github/copilot || echo") {
		t.Error("Script should install npm packages individually with failure guards")
	}
	if !strings.Contains(script, "npm install -g cline || echo") {
		t.Error("Script should include all npm packages as separate guarded commands")
	}
}

func TestGenerateInstallScriptIncludesDiagnosticsAndVerification(t *testing.T) {
	config := &PackagesConfig{}
	script := config.GenerateInstallScript()

	if !strings.Contains(script, "=== Construct setup diagnostics ===") {
		t.Error("Script should include setup diagnostics header")
	}
	if !strings.Contains(script, "mise: $(mise --version") {
		t.Error("Script should include mise version diagnostics")
	}
	if !strings.Contains(script, "Configuring npm global prefix") {
		t.Error("Script should configure npm prefix before npm installs")
	}
	if !strings.Contains(script, "npm config set prefix \"$HOME/.npm-global\"") {
		t.Error("Script should set npm global prefix to $HOME/.npm-global")
	}
	if !strings.Contains(script, "export BUN_INSTALL=\"$HOME/.bun\"") {
		t.Error("Script should set BUN_INSTALL before installing bun")
	}
	if !strings.Contains(script, "export PATH=\"$BUN_INSTALL/bin:$PATH\"") {
		t.Error("Script should expose bun on PATH before running the installer")
	}
	if !strings.Contains(script, "curl -fsSL https://bun.sh/install | bash") {
		t.Error("Script should install bun using the official bun.sh installer")
	}
	if !strings.Contains(script, "Bun already installed; skipping.") {
		t.Error("Script should guard bun installation when bun is already available")
	}
	if !strings.Contains(script, "Post-install command verification") {
		t.Error("Script should include post-install command verification section")
	}
	if !strings.Contains(script, "for cmd in claude amp copilot opencode") {
		t.Error("Script should verify key agent commands after installation")
	}
	if !strings.Contains(script, "If these agents are expected, re-run: construct sys packages install") {
		t.Error("Script should include guidance when expected commands are missing")
	}
}

func TestGenerateTopgradeConfigClaudeCodeCommand(t *testing.T) {
	config := &PackagesConfig{
		Tools: ToolsConfig{
			Mise: true,
		},
	}
	result := config.GenerateTopgradeConfig()

	// Baked agents live at root-owned /usr/local/bin and update on the image
	// lane. In-guest self-updaters would EACCES or create shadowing bind
	// copies, so the generated config must carry NO [commands] for them.
	if strings.Contains(result, "claude update") {
		t.Error("topgrade config must not update baked claude in-guest")
	}
	if strings.Contains(result, "agy update") {
		t.Error("topgrade config must not update baked agy in-guest")
	}
	if strings.Contains(result, "pi update") {
		t.Error("topgrade config must not update baked pi in-guest")
	}
	if strings.Contains(result, "[commands]") {
		t.Error("topgrade config must not carry a [commands] section for baked agents")
	}
	if !strings.Contains(result, `"claude_code",`) {
		t.Error("topgrade config must disable built-in claude_code step to avoid duplicate/conflicting Claude update runs")
	}
	if !strings.Contains(result, `"pi",`) {
		t.Error("topgrade config must disable built-in pi step: topgrade 17.4+ runs pi update against the baked root-owned /usr/local/bin/pi and one EACCES fails the whole pass")
	}
	if !strings.Contains(result, `"mise",`) || !strings.Contains(result, "ignore_failures = [") {
		t.Error("topgrade config should ignore mise failures to prevent transient API errors from failing whole update")
	}
}

func TestGenerateTopgradeConfigNoMiseWhenToolDisabled(t *testing.T) {
	config := &PackagesConfig{
		Tools: ToolsConfig{
			Mise: false,
		},
	}
	result := config.GenerateTopgradeConfig()

	if !strings.Contains(result, `"mise",`) {
		t.Error("topgrade config must disable mise step when tool is disabled")
	}
	if strings.Contains(result, "ignore_failures = [") {
		t.Error("topgrade config should not include ignore_failures when mise is disabled")
	}
}

func TestLoadPackages(t *testing.T) {
	// Setup temporary home for config
	tmpDir, err := os.MkdirTemp("", "construct-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	originalHome := os.Getenv("HOME")
	os.Setenv("HOME", tmpDir)
	defer os.Setenv("HOME", originalHome)

	configDir := GetConfigDir()
	err = os.MkdirAll(configDir, 0755)
	if err != nil {
		t.Fatalf("Failed to create config dir: %v", err)
	}

	// Test missing file
	config, err := LoadPackages()
	if err != nil {
		t.Errorf("Expected no error for missing file, got %v", err)
	}
	if config == nil {
		t.Error("Expected non-nil config for missing file")
	}

	// Test valid file
	testConfig := `
[apt]
packages = ["htop"]
`
	err = os.WriteFile(filepath.Join(configDir, "packages.toml"), []byte(testConfig), 0644)
	if err != nil {
		t.Fatalf("Failed to write test packages.toml: %v", err)
	}

	config, err = LoadPackages()
	if err != nil {
		t.Errorf("Failed to load packages.toml: %v", err)
	}
	if len(config.Apt.Packages) != 1 || config.Apt.Packages[0] != "htop" {
		t.Errorf("Expected 1 apt package 'htop', got %v", config.Apt.Packages)
	}

	// Test invalid file
	err = os.WriteFile(filepath.Join(configDir, "packages.toml"), []byte("invalid = toml = structure"), 0644)
	if err != nil {
		t.Fatalf("Failed to write invalid packages.toml: %v", err)
	}

	_, err = LoadPackages()
	if err == nil {
		t.Error("Expected error for invalid TOML, got nil")
	}
}

func TestPiConfigParsing(t *testing.T) {
	testConfig := `
[pi]
packages = ["npm:@estebanforge/pi-agentmemory", "git:github.com/jnsahaj/pi-agent-browser-screenshot"]
`
	var config PackagesConfig
	if err := toml.Unmarshal([]byte(testConfig), &config); err != nil {
		t.Fatalf("Failed to parse [pi] section: %v", err)
	}

	want := []string{
		"npm:@estebanforge/pi-agentmemory",
		"git:github.com/jnsahaj/pi-agent-browser-screenshot",
	}
	if got := len(config.Pi.Packages); got != len(want) {
		t.Fatalf("Expected %d Pi packages, got %d", len(want), got)
	}

	cases := make([]struct {
		idx  int
		want string
	}, len(want))
	for i, w := range want {
		cases[i] = struct {
			idx  int
			want string
		}{idx: i, want: w}
	}
	for _, tc := range cases {
		if got := config.Pi.Packages[tc.idx]; got != tc.want {
			t.Errorf("Pi package[%d] = %q; want %q", tc.idx, got, tc.want)
		}
	}
}

func TestGenerateInstallScriptWithPiPackages(t *testing.T) {
	config := &PackagesConfig{
		Pi: PiConfig{
			Packages: []string{"npm:pi-unified-exec", "git:github.com/user/repo"},
		},
	}
	script := config.GenerateInstallScript()

	if !strings.Contains(script, "Installing Pi extension packages") {
		t.Error("Script should contain Pi packages section")
	}
	if !strings.Contains(script, "if command -v pi &> /dev/null; then") {
		t.Error("Script should guard the Pi block with a `command -v pi` check")
	}
	// Each source is passed verbatim to `pi install`.
	if !strings.Contains(script, "pi install npm:pi-unified-exec") {
		t.Error("Script should invoke `pi install` with the npm source verbatim")
	}
	if !strings.Contains(script, "pi install git:github.com/user/repo") {
		t.Error("Script should invoke `pi install` with the git source verbatim")
	}
	// The guard's else branch must warn when `pi` is absent so a missing binary
	// is surfaced rather than silently dropping configured extensions.
	if !strings.Contains(script, "pi not found; skipping Pi packages") {
		t.Error("Script should emit the 'pi not found; skipping Pi packages' else-branch warning")
	}
	// No Pi packages configured => no Pi block emitted at all.
	empty := (&PackagesConfig{}).GenerateInstallScript()
	if strings.Contains(empty, "Installing Pi extension packages") {
		t.Error("Script should not emit a Pi section when no Pi packages are configured")
	}
}
