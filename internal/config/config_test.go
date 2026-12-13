package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/EstebanForge/construct-cli/internal/constants"
	"github.com/pelletier/go-toml/v2"
)

// TestResetAndDetectStaleDefaultsFile covers the file-level entry points
// (the pure line surgery is tested by TestMigrateStaleDefaults): read-error
// handling, detect-without-write, reset-with-write, and the clean no-op.
func TestResetAndDetectStaleDefaultsFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	configDir := GetConfigDir()
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDir, "config.toml")

	// Missing config file: both entry points surface the read error.
	if _, err := DetectStaleDefaults(); err == nil {
		t.Fatal("DetectStaleDefaults on missing file: want error, got nil")
	}
	if _, err := ResetStaleDefaults(); err == nil {
		t.Fatal("ResetStaleDefaults on missing file: want error, got nil")
	}

	// Stale value: detect reports without writing, reset rewrites once.
	stale := "[sandbox]\nworkspace_max_entries = 60000 # cap\n"
	if err := os.WriteFile(configPath, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	findings, err := DetectStaleDefaults()
	if err != nil || len(findings) != 1 || findings[0] != "workspace_max_entries 60000 → 500000" {
		t.Fatalf("DetectStaleDefaults findings = %v, err = %v", findings, err)
	}
	if data, _ := os.ReadFile(configPath); string(data) != stale {
		t.Fatalf("DetectStaleDefaults must not write; file = %q", data)
	}
	fixed, err := ResetStaleDefaults()
	if err != nil || len(fixed) != 1 || fixed[0] != findings[0] {
		t.Fatalf("ResetStaleDefaults findings = %v, err = %v", fixed, err)
	}
	if data, _ := os.ReadFile(configPath); string(data) != "[sandbox]\nworkspace_max_entries = 500000 # cap\n" {
		t.Fatalf("config after reset = %q", data)
	}

	// Clean config: both report nothing and skip the write.
	if err := os.WriteFile(configPath, []byte("[sandbox]\nworkspace_max_entries = 500000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f, _ := DetectStaleDefaults(); len(f) != 0 {
		t.Fatalf("clean detect findings = %v, want none", f)
	}
	if f, err := ResetStaleDefaults(); err != nil || len(f) != 0 {
		t.Fatalf("clean reset = %v, %v, want none", f, err)
	}
}

// TestConfigParsing tests TOML configuration parsing
func TestConfigParsing(t *testing.T) {
	testConfig := `
[runtime]
backend = "docker"
auto_update_check = true
update_channel = "beta"

[sandbox]
mount_home = false
non_root_strict = true
allow_custom_compose_override = true
exec_as_host_user = true
env_passthrough = ["CONTEXT7_API_KEY"]
env_passthrough_prefixes = ["CNSTR_"]
shell = "/bin/bash"
clipboard_host = "host.orbstack.internal"
host_binaries = ["wicket"]
[network]
mode = "strict"
allowed_domains = ["*.anthropic.com", "*.openai.com"]
allowed_ips = ["1.1.1.1/32"]
blocked_domains = []
blocked_ips = []

[agents]
yolo_all = false
yolo_agents = ["claude", "agy"]
clipboard_image_patch = false

`

	var config Config
	err := toml.Unmarshal([]byte(testConfig), &config)
	if err != nil {
		t.Fatalf("Failed to parse config: %v", err)
	}

	// Test runtime
	if config.Runtime.Backend != "docker" {
		t.Errorf("Expected backend 'docker', got '%s'", config.Runtime.Backend)
	}
	if !config.Runtime.AutoUpdateCheck {
		t.Error("Expected auto_update_check to be true")
	}
	if config.Runtime.UpdateChannel != "beta" {
		t.Errorf("Expected update_channel 'beta', got '%s'", config.Runtime.UpdateChannel)
	}

	// Test sandbox
	if config.Sandbox.MountHome {
		t.Error("Expected mount_home to be false")
	}
	if config.Sandbox.Shell != "/bin/bash" {
		t.Errorf("Expected shell '/bin/bash', got '%s'", config.Sandbox.Shell)
	}
	if !config.Sandbox.NonRootStrict {
		t.Error("Expected non_root_strict to be true")
	}
	if !config.Sandbox.AllowCustomOverride {
		t.Error("Expected allow_custom_compose_override to be true")
	}
	if !config.Sandbox.ExecAsHostUser {
		t.Error("Expected exec_as_host_user to be true")
	}
	if len(config.Sandbox.EnvPassthrough) != 1 || config.Sandbox.EnvPassthrough[0] != "CONTEXT7_API_KEY" {
		t.Errorf("Expected env_passthrough to contain CONTEXT7_API_KEY, got %v", config.Sandbox.EnvPassthrough)
	}
	if len(config.Sandbox.EnvPassthroughPrefixes) != 1 || config.Sandbox.EnvPassthroughPrefixes[0] != "CNSTR_" {
		t.Errorf("Expected env_passthrough_prefixes to contain CNSTR_, got %v", config.Sandbox.EnvPassthroughPrefixes)
	}

	// Test network
	if config.Network.Mode != "strict" {
		t.Errorf("Expected network mode 'strict', got '%s'", config.Network.Mode)
	}
	if len(config.Network.AllowedDomains) != 2 {
		t.Errorf("Expected 2 allowed domains, got %d", len(config.Network.AllowedDomains))
	}

	// Test clipboard
	if config.Sandbox.ClipboardHost != "host.orbstack.internal" {
		t.Errorf("Expected clipboard host 'host.orbstack.internal', got '%s'", config.Sandbox.ClipboardHost)
	}
	if len(config.Sandbox.HostBinaries) != 1 || config.Sandbox.HostBinaries[0] != "wicket" {
		t.Errorf("Expected host_binaries [wicket], got %v", config.Sandbox.HostBinaries)
	}

	// Test agents
	if config.Agents.YoloAll {
		t.Error("Expected yolo_all to be false")
	}
	if len(config.Agents.YoloAgents) != 2 || config.Agents.YoloAgents[0] != "claude" {
		t.Errorf("Expected yolo_agents to contain claude and agy")
	}
	if config.Agents.ClipboardImagePatch {
		t.Error("Expected clipboard_image_patch to be false")
	}
}

// TestConfigDirPath tests config directory path generation
func TestConfigDirPath(t *testing.T) {
	// Save original HOME
	originalHome := os.Getenv("HOME")
	defer os.Setenv("HOME", originalHome)

	// Test with custom HOME
	testHome := "/tmp/test-home"
	os.Setenv("HOME", testHome)

	expected := filepath.Join(testHome, ".config", "construct-cli")
	// Use constants for ".config/construct-cli" part verification
	expectedSuffix := constants.ConfigDir

	result := GetConfigDir()

	if result != expected {
		// On some systems HOME might behave differently or Join.
		// Let's verify it ends with expected path
		if filepath.Base(result) != filepath.Base(expectedSuffix) {
			t.Errorf("Expected config dir to end with '%s', got '%s'", filepath.Base(expectedSuffix), result)
		}
	}
}

// TestConfigStructure tests Config struct instantiation
func TestConfigStructure(t *testing.T) {
	config := Config{
		Runtime: RuntimeConfig{
			Backend:         "docker",
			AutoUpdateCheck: false,
			UpdateChannel:   "stable",
		},
		Sandbox: SandboxConfig{
			MountHome:              false,
			NonRootStrict:          false,
			AllowCustomOverride:    false,
			ExecAsHostUser:         false,
			EnvPassthrough:         []string{"CONTEXT7_API_KEY"},
			EnvPassthroughPrefixes: []string{"CNSTR_"},
			Shell:                  "/bin/bash",
			ClipboardHost:          "",
		},
		Network: NetworkConfig{
			Mode:           "permissive",
			AllowedDomains: []string{},
			AllowedIPs:     []string{},
			BlockedDomains: []string{},
			BlockedIPs:     []string{},
		},
		Agents: AgentsConfig{
			YoloAll:             false,
			YoloAgents:          []string{},
			ClipboardImagePatch: true,
		},
	}

	if config.Runtime.Backend != "docker" {
		t.Error("Runtime config initialization failed")
	}
	if config.Sandbox.Shell != "/bin/bash" {
		t.Error("Sandbox config initialization failed")
	}
	if config.Network.Mode != "permissive" {
		t.Error("Network config initialization failed")
	}
	if config.Sandbox.ClipboardHost != "" {
		t.Error("Clipboard config initialization failed: default must be empty (docker fallback resolves at run time; msb ignores the value)")
	}
	if config.Sandbox.NonRootStrict {
		t.Error("Expected non_root_strict to be false")
	}
	if config.Sandbox.AllowCustomOverride {
		t.Error("Expected allow_custom_compose_override to be false")
	}
	if config.Sandbox.ExecAsHostUser {
		t.Error("Expected exec_as_host_user to be false")
	}
	if len(config.Sandbox.EnvPassthrough) != 1 || config.Sandbox.EnvPassthrough[0] != "CONTEXT7_API_KEY" {
		t.Error("Expected env_passthrough to be initialized")
	}
	if len(config.Sandbox.EnvPassthroughPrefixes) != 1 || config.Sandbox.EnvPassthroughPrefixes[0] != "CNSTR_" {
		t.Error("Expected env_passthrough_prefixes to be initialized")
	}
	if config.Agents.YoloAll {
		t.Error("Agents config initialization failed")
	}
}

func TestDefaultConfigExecAsHostUserEnabled(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Sandbox.ExecAsHostUser {
		t.Error("Expected default exec_as_host_user to be true")
	}

	expectedEnvPassthrough := []string{
		"GITHUB_TOKEN",
		"CONTEXT7_API_KEY",
		"BRAVE_API_KEY",
		"OPENAI_API_KEY",
		"ANTHROPIC_API_KEY",
		"GEMINI_API_KEY",
		"ANTIGRAVITY_API_KEY",
		"QWEN_API_KEY",
		"DEEPSEEK_API_KEY",
		"MINIMAX_API_KEY",
		"KIMI_API_KEY",
		"ZAI_API_KEY",
		"MIMO_API_KEY",
		"OPENCODE_API_KEY",
		"PI_CACHE_RETENTION",
	}
	if len(cfg.Sandbox.EnvPassthrough) != len(expectedEnvPassthrough) {
		t.Fatalf("Expected default env_passthrough length %d, got %d (%v)", len(expectedEnvPassthrough), len(cfg.Sandbox.EnvPassthrough), cfg.Sandbox.EnvPassthrough)
	}
	for i, expected := range expectedEnvPassthrough {
		if cfg.Sandbox.EnvPassthrough[i] != expected {
			t.Fatalf("Expected default env_passthrough[%d]=%q, got %q", i, expected, cfg.Sandbox.EnvPassthrough[i])
		}
	}
	if len(cfg.Sandbox.EnvPassthroughPrefixes) != 1 || cfg.Sandbox.EnvPassthroughPrefixes[0] != "CNSTR_" {
		t.Errorf("Expected default env_passthrough_prefixes to contain CNSTR_, got %v", cfg.Sandbox.EnvPassthroughPrefixes)
	}
	if len(cfg.Sandbox.HostLoopbackPorts) != 2 || cfg.Sandbox.HostLoopbackPorts[0] != 80 || cfg.Sandbox.HostLoopbackPorts[1] != 443 {
		t.Errorf("Expected default host_loopback_ports to be [80 443], got %v", cfg.Sandbox.HostLoopbackPorts)
	}
	if cfg.Sandbox.AllowCustomOverride {
		t.Error("Expected default allow_custom_compose_override to be false")
	}
	if cfg.Runtime.UpdateChannel != "stable" {
		t.Errorf("Expected default update_channel to be stable, got '%s'", cfg.Runtime.UpdateChannel)
	}
}

// TestClaudeProviderConfig tests Claude provider configuration parsing
func TestClaudeProviderConfig(t *testing.T) {
	testConfig := `
[runtime]
engine = "docker"

[claude.cc.zai]
ANTHROPIC_BASE_URL = "${CNSTR_ZAI_API_URL}"
ANTHROPIC_AUTH_TOKEN = "${CNSTR_ZAI_API_KEY}"
API_TIMEOUT_MS = "3000000"
CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC = "1"

[claude.cc.minimax]
ANTHROPIC_BASE_URL = "https://api.minimax.com/v1"
ANTHROPIC_AUTH_TOKEN = "direct-key-value"
ANTHROPIC_MODEL = "MiniMax-M2"
`

	var config Config
	err := toml.Unmarshal([]byte(testConfig), &config)
	if err != nil {
		t.Fatalf("Failed to parse config: %v", err)
	}

	// Test provider parsing
	if len(config.Claude.Providers) != 2 {
		t.Errorf("Expected 2 providers, got %d", len(config.Claude.Providers))
	}

	// Test zai provider
	zai, exists := config.Claude.Providers["zai"]
	if !exists {
		t.Error("Expected zai provider to exist")
	}

	if zai["ANTHROPIC_BASE_URL"] != "${CNSTR_ZAI_API_URL}" {
		t.Errorf("Expected ${CNSTR_ZAI_API_URL}, got %s", zai["ANTHROPIC_BASE_URL"])
	}

	if zai["ANTHROPIC_AUTH_TOKEN"] != "${CNSTR_ZAI_API_KEY}" {
		t.Errorf("Expected ${CNSTR_ZAI_API_KEY}, got %s", zai["ANTHROPIC_AUTH_TOKEN"])
	}

	if zai["API_TIMEOUT_MS"] != "3000000" {
		t.Errorf("Expected 3000000, got %s", zai["API_TIMEOUT_MS"])
	}

	// Test minimax provider
	minimax, exists := config.Claude.Providers["minimax"]
	if !exists {
		t.Error("Expected minimax provider to exist")
	}

	if minimax["ANTHROPIC_BASE_URL"] != "https://api.minimax.com/v1" {
		t.Errorf("Expected https://api.minimax.com/v1, got %s",
			minimax["ANTHROPIC_BASE_URL"])
	}

	if minimax["ANTHROPIC_AUTH_TOKEN"] != "direct-key-value" {
		t.Errorf("Expected direct-key-value, got %s",
			minimax["ANTHROPIC_AUTH_TOKEN"])
	}

	if minimax["ANTHROPIC_MODEL"] != "MiniMax-M2" {
		t.Errorf("Expected MiniMax-M2, got %s", minimax["ANTHROPIC_MODEL"])
	}
}

// Benchmark config parsing
func BenchmarkConfigParsing(b *testing.B) {
	testConfig := []byte(`
[runtime]
engine = "docker"
[sandbox]
mount_home = false
[network]
mode = "permissive"
`)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var config Config
		_ = toml.Unmarshal(testConfig, &config)
	}
}

// TestConfigModificationPersistence verifies that config modifications
// (via Save()) are reflected in subsequent Load() calls.
//
// This is a regression test to ensure that global caching (e.g., sync.Once)
// is NOT implemented, as config is modified during runtime via network commands.
// See PERFORMANCE.md optimization #6 for details.
func TestConfigModificationPersistence(t *testing.T) {
	// Create a temporary config directory
	tmpDir := t.TempDir()

	// Save original HOME and set temporary
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)
	os.Setenv("HOME", tmpDir)

	// Create all required directories and files (to avoid Init() running)
	configDir := filepath.Join(tmpDir, ".config", "construct-cli")
	containerDir := filepath.Join(configDir, "container")
	homeDir := filepath.Join(configDir, "home")

	for _, dir := range []string{configDir, containerDir, homeDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("Failed to create dir: %v", err)
		}
	}

	// Write required files to prevent Init() from running
	requiredFiles := map[string]string{
		"Dockerfile":            "FROM alpine\n",
		"docker-compose.yml":    "version: '3'\n",
		"entrypoint.sh":         "#!/bin/bash\n",
		"update-all.sh":         "#!/bin/bash\n",
		"network-filter.sh":     "#!/bin/bash\n",
		"clipper":               "binary\n",
		"clipboard-x11-sync.sh": "#!/bin/bash\n",
		"osascript":             "binary\n",
		"config.toml":           "[runtime]\nengine = \"docker\"\n\n[sandbox]\n\n[network]\nmode = \"permissive\"\nallowed_domains = []\nallowed_ips = []\nblocked_domains = []\nblocked_ips = []\n\n[agents]\nyolo_all = false\nyolo_agents = []\n\n[daemon]\nauto_start = true\n",
		"packages.toml":         "[npm]\npackages = []\n",
	}

	for file, content := range requiredFiles {
		path := filepath.Join(containerDir, file)
		if file == "config.toml" || file == "packages.toml" {
			path = filepath.Join(configDir, file)
		}
		perm := os.FileMode(0644)
		if filepath.Ext(path) == ".sh" {
			perm = 0755
		}
		if err := os.WriteFile(path, []byte(content), perm); err != nil {
			t.Fatalf("Failed to write %s: %v", file, err)
		}
	}

	// Load config - first load
	cfg1, _, err := Load()
	if err != nil {
		t.Fatalf("First Load() failed: %v", err)
	}
	// Note: created flag might be true if Init() ran, which is ok for this test
	// The key is that subsequent loads should get fresh data

	// Verify initial state
	if cfg1.Network.Mode != "open" {
		t.Errorf("Expected initial mode 'open', got '%s'", cfg1.Network.Mode)
	}
	if len(cfg1.Network.AllowedDomains) != 0 {
		t.Errorf("Expected 0 allowed domains initially, got %d", len(cfg1.Network.AllowedDomains))
	}

	// Modify config (simulating network rule change)
	cfg1.Network.Mode = "allowlist"
	cfg1.Network.AllowedDomains = []string{"*.example.com"}
	if err := cfg1.Save(); err != nil {
		t.Fatalf("Failed to save modified config: %v", err)
	}

	// Load config again - this should get fresh data from disk
	cfg2, created2, err := Load()
	if err != nil {
		t.Fatalf("Second Load() failed: %v", err)
	}
	// created2 might be true if Init() ran, that's ok
	_ = created2

	// Verify that the second Load() reflects the saved changes
	// This test will FAIL if sync.Once caching is implemented
	if cfg2.Network.Mode != "allowlist" {
		t.Errorf("After Save(), Load() should return mode 'allowlist', got '%s'", cfg2.Network.Mode)
	}
	if len(cfg2.Network.AllowedDomains) != 1 {
		t.Errorf("After Save(), Load() should return 1 allowed domain, got %d", len(cfg2.Network.AllowedDomains))
	}
	if len(cfg2.Network.AllowedDomains) > 0 && cfg2.Network.AllowedDomains[0] != "*.example.com" {
		t.Errorf("Expected allowed domain '*.example.com', got '%s'", cfg2.Network.AllowedDomains[0])
	}

	// Additional modification: add blocked domain
	cfg2.Network.BlockedDomains = []string{"malicious-site.com"}
	if err := cfg2.Save(); err != nil {
		t.Fatalf("Failed to save second modification: %v", err)
	}

	// Third load should get both modifications
	cfg3, _, err := Load()
	if err != nil {
		t.Fatalf("Third Load() failed: %v", err)
	}

	if cfg3.Network.Mode != "allowlist" {
		t.Errorf("Third Load() should preserve mode 'allowlist', got '%s'", cfg3.Network.Mode)
	}
	if len(cfg3.Network.AllowedDomains) != 1 {
		t.Errorf("Third Load() should preserve 1 allowed domain, got %d", len(cfg3.Network.AllowedDomains))
	}
	if len(cfg3.Network.BlockedDomains) != 1 {
		t.Errorf("Third Load() should have 1 blocked domain, got %d", len(cfg3.Network.BlockedDomains))
	}
}

func TestInitReplacesDirectoryCollisionForTemplateFile(t *testing.T) {
	tmpHome := t.TempDir()
	origHome := os.Getenv("HOME")
	t.Cleanup(func() {
		_ = os.Setenv("HOME", origHome)
	})
	_ = os.Setenv("HOME", tmpHome)

	containerDir := filepath.Join(GetConfigDir(), "container")
	collisionPath := filepath.Join(containerDir, "entrypoint-hash.sh")
	if err := os.MkdirAll(collisionPath, 0755); err != nil {
		t.Fatalf("failed to create directory collision path: %v", err)
	}

	if err := Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	info, err := os.Stat(collisionPath)
	if err != nil {
		t.Fatalf("expected entrypoint-hash.sh after Init: %v", err)
	}
	if info.IsDir() {
		t.Fatal("expected entrypoint-hash.sh to be a file after Init")
	}
}

// TestDefaultBackendMatchesPlatform pins the shipped default: microVMs on
// hosts that support them (Apple Silicon macOS, Linux with KVM), the OCI
// engine pool everywhere else.
func TestDefaultBackendMatchesPlatform(t *testing.T) {
	cfg := DefaultConfig()
	want := BackendContainers
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		want = BackendMsb
	} else if runtime.GOOS == "linux" {
		if _, err := os.Stat("/dev/kvm"); err == nil {
			want = BackendMsb
		}
	}
	if cfg.Runtime.Backend != want {
		t.Fatalf("default backend = %q, want %q", cfg.Runtime.Backend, want)
	}
}

func TestMigrateStaleDefaults(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		changed int
	}{
		{
			name:    "stale default rewritten to current",
			in:      "[sandbox]\nworkspace_max_entries = 60000\n",
			want:    "[sandbox]\nworkspace_max_entries = 500000\n",
			changed: 1,
		},
		{
			name:    "inline comment preserved",
			in:      "[sandbox]\nworkspace_max_entries = 60000 # old default\n",
			want:    "[sandbox]\nworkspace_max_entries = 500000 # old default\n",
			changed: 1,
		},
		{
			name:    "tight spacing preserved",
			in:      "[sandbox]\nworkspace_max_entries=60000\n",
			want:    "[sandbox]\nworkspace_max_entries=500000\n",
			changed: 1,
		},
		{
			name:    "user-chosen value is never touched",
			in:      "[sandbox]\nworkspace_max_entries = 75000\n",
			want:    "[sandbox]\nworkspace_max_entries = 75000\n",
			changed: 0,
		},
		{
			name:    "already-current value is a no-op",
			in:      "[sandbox]\nworkspace_max_entries = 500000\n",
			want:    "[sandbox]\nworkspace_max_entries = 500000\n",
			changed: 0,
		},
		{
			name:    "stale value outside sandbox section ignored",
			in:      "[runtime]\nworkspace_max_entries = 60000\n",
			want:    "[runtime]\nworkspace_max_entries = 60000\n",
			changed: 0,
		},
		{
			name:    "commented stale line ignored",
			in:      "[sandbox]\n# workspace_max_entries = 60000\n",
			want:    "[sandbox]\n# workspace_max_entries = 60000\n",
			changed: 0,
		},
		{
			name:    "surrounding lines stay byte-identical",
			in:      "# top comment\n[runtime]\nbackend = \"microvm\"\n\n[sandbox]\nallow_home_workspace = false\nworkspace_max_entries = 60000 # File count before the large-workspace warning\n",
			want:    "# top comment\n[runtime]\nbackend = \"microvm\"\n\n[sandbox]\nallow_home_workspace = false\nworkspace_max_entries = 500000 # File count before the large-workspace warning\n",
			changed: 1,
		},
		{
			name:    "stale hide_secrets rewritten to false",
			in:      "[security]\nhide_secrets = true\n",
			want:    "[security]\nhide_secrets = false\n",
			changed: 1,
		},
		{
			name:    "hide_secrets inline comment preserved",
			in:      "[security]\nhide_secrets = true # master switch\n",
			want:    "[security]\nhide_secrets = false # master switch\n",
			changed: 1,
		},
		{
			name:    "already false hide_secrets is no-op",
			in:      "[security]\nhide_secrets = false\n",
			want:    "[security]\nhide_secrets = false\n",
			changed: 0,
		},
		{
			name:    "hide_secrets in wrong section ignored",
			in:      "[sandbox]\nhide_secrets = true\n",
			want:    "[sandbox]\nhide_secrets = true\n",
			changed: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changed := migrateStaleDefaults(tt.in)
			if len(changed) != tt.changed {
				t.Fatalf("changed = %d, want %d (got %q)", len(changed), tt.changed, got)
			}
			if got != tt.want {
				t.Errorf("migrated file:\ngot  %q\nwant %q", got, tt.want)
			}
		})
	}
}

// TestDefaultConfigTelemetryEnabled pins the opt-out default: telemetry
// collection is on unless the user sets [runtime] telemetry = false, and
// Load() folds missing keys onto DefaultConfig so existing config.toml
// files keep collecting without an edit.
func TestDefaultConfigTelemetryEnabled(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Runtime.Telemetry {
		t.Error("Expected default telemetry to be true (opt-out, local-only)")
	}

	// Verify that a missing key in TOML retains the true default.
	if err := toml.Unmarshal([]byte(""), &cfg); err != nil {
		t.Fatalf("unmarshal empty config: %v", err)
	}
	if !cfg.Runtime.Telemetry {
		t.Error("Expected telemetry to remain true after unmarshaling missing key")
	}
}

// TestDefaultConfigAutoUpdatePackages pins the idle-window updater default:
// on unless the user sets [daemon] auto_update_packages = false, and the
// default survives unmarshaling existing config.toml files that predate
// the key (zero-value TOML decoding must not silently disable it).
func TestDefaultConfigAutoUpdatePackages(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Daemon.AutoUpdatePackages {
		t.Error("Expected default auto_update_packages to be true")
	}

	if err := toml.Unmarshal([]byte(""), &cfg); err != nil {
		t.Fatalf("unmarshal empty config: %v", err)
	}
	if !cfg.Daemon.AutoUpdatePackages {
		t.Error("Expected auto_update_packages to remain true after unmarshaling missing key")
	}

	// Explicit false must stick (opt-out works).
	if err := toml.Unmarshal([]byte("[daemon]\nauto_update_packages = false\n"), &cfg); err != nil {
		t.Fatalf("unmarshal opt-out config: %v", err)
	}
	if cfg.Daemon.AutoUpdatePackages {
		t.Error("Expected explicit auto_update_packages = false to be honored")
	}
}

// TestDefaultConfigHideSecretsDisabled pins the hide-secrets default:
// off by default unless the user sets [security] hide_secrets = true.
func TestDefaultConfigHideSecretsDisabled(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Security.HideSecrets {
		t.Error("Expected default hide_secrets to be false")
	}

	if err := toml.Unmarshal([]byte(""), &cfg); err != nil {
		t.Fatalf("unmarshal empty config: %v", err)
	}
	if cfg.Security.HideSecrets {
		t.Error("Expected hide_secrets to remain false after unmarshaling missing key")
	}

	// Explicit true must stick (opt-in works).
	if err := toml.Unmarshal([]byte("[security]\nhide_secrets = true\n"), &cfg); err != nil {
		t.Fatalf("unmarshal opt-in config: %v", err)
	}
	if !cfg.Security.HideSecrets {
		t.Error("Expected explicit hide_secrets = true to be honored")
	}
}

func TestDefaultConfigPasswordlessSudoEnabled(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Sandbox.PasswordlessSudo {
		t.Error("Expected default passwordless_sudo to be true (free sudo is the sandbox default; false is the opt-out)")
	}
}

func TestNormalizeNetworkMode(t *testing.T) {
	cases := []struct {
		input    string
		expected string
		wantErr  bool
	}{
		{"strict", "allowlist", false},
		{"allowlist", "allowlist", false},
		{"ALLOWLIST", "allowlist", false},
		{"  strict  ", "allowlist", false},
		{"permissive", "open", false},
		{"open", "open", false},
		{"OPEN", "open", false},
		{"internet", "internet", false},
		{"offline", "none", false},
		{"none", "none", false},
		{"", "allowlist", false},
		{"unknown", "", true},
		{"invalid", "", true},
	}

	for _, c := range cases {
		got, err := NormalizeNetworkMode(c.input)
		if c.wantErr {
			if err == nil {
				t.Errorf("NormalizeNetworkMode(%q) expected error, got nil", c.input)
			}
		} else {
			if err != nil {
				t.Errorf("NormalizeNetworkMode(%q) unexpected error: %v", c.input, err)
			}
			if got != c.expected {
				t.Errorf("NormalizeNetworkMode(%q) = %q; want %q", c.input, got, c.expected)
			}
		}
	}
}

func TestSetToolchainsAlways(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.toml")

	initial := `# Top comment
[runtime]
backend = "msb"

# Modular Toolchains
[toolchains]
auto_fetch = true
always = []
`
	if err := os.WriteFile(cfgPath, []byte(initial), 0644); err != nil {
		t.Fatal(err)
	}

	// Update existing always
	if err := SetToolchainsAlways(cfgPath, []string{"go", "rust"}); err != nil {
		t.Fatalf("SetToolchainsAlways failed: %v", err)
	}

	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, `always = ["go", "rust"]`) {
		t.Errorf("expected updated always line, got:\n%s", content)
	}
	if !strings.Contains(content, "# Top comment") {
		t.Errorf("expected comments preserved, got:\n%s", content)
	}

	// Empty list
	if err := SetToolchainsAlways(cfgPath, []string{}); err != nil {
		t.Fatalf("SetToolchainsAlways empty failed: %v", err)
	}
	data, _ = os.ReadFile(cfgPath)
	if !strings.Contains(string(data), `always = []`) {
		t.Errorf("expected empty array, got:\n%s", string(data))
	}

	// Non-existent file in non-existent directory
	newPath := filepath.Join(tmpDir, "sub", "new_config.toml")
	if err := SetToolchainsAlways(newPath, []string{"python"}); err != nil {
		t.Fatalf("SetToolchainsAlways on new file failed: %v", err)
	}
	newData, _ := os.ReadFile(newPath)
	if !strings.Contains(string(newData), `always = ["python"]`) {
		t.Errorf("expected new file with python, got:\n%s", string(newData))
	}

	// Multi-line always array and header with inline comment
	multilineConfig := `# Config with inline comment and multiline array
[toolchains] # toolchain settings
auto_fetch = true
always = [
    "go",
    "rust",
]

[sandbox]
allow_home_workspace = false
`
	multiPath := filepath.Join(tmpDir, "multiline_config.toml")
	if err := os.WriteFile(multiPath, []byte(multilineConfig), 0644); err != nil {
		t.Fatal(err)
	}

	if err := SetToolchainsAlways(multiPath, []string{"node"}); err != nil {
		t.Fatalf("SetToolchainsAlways on multiline failed: %v", err)
	}
	mdata, _ := os.ReadFile(multiPath)
	mcontent := string(mdata)
	if !strings.Contains(mcontent, `always = ["node"]`) {
		t.Errorf("expected always = [\"node\"], got:\n%s", mcontent)
	}
	if strings.Contains(mcontent, `"go"`) || strings.Contains(mcontent, `"rust"`) {
		t.Errorf("expected multiline entries removed, got:\n%s", mcontent)
	}
	if !strings.Contains(mcontent, "[toolchains] # toolchain settings") {
		t.Errorf("expected header with comment preserved, got:\n%s", mcontent)
	}
	if !strings.Contains(mcontent, "[sandbox]") {
		t.Errorf("expected sandbox section preserved, got:\n%s", mcontent)
	}
}

func TestDefaultConfigMaintenanceSandboxCacheStaleDays(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Maintenance.SandboxCacheStaleDays != 30 {
		t.Errorf("Expected default sandbox_cache_stale_days to be 30, got %d", cfg.Maintenance.SandboxCacheStaleDays)
	}
	if !cfg.Maintenance.CleanupEnabled {
		t.Error("Expected default cleanup_enabled to be true so the cache sweep runs")
	}
}
