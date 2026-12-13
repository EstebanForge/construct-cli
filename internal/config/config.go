// Package config manages configuration loading and persistence.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/EstebanForge/construct-cli/internal/constants"
	"github.com/EstebanForge/construct-cli/internal/templates"
	"github.com/EstebanForge/construct-cli/internal/ui"
	"github.com/pelletier/go-toml/v2"
)

// Config represents the root configuration.
type Config struct {
	Runtime     RuntimeConfig     `toml:"runtime"`
	Sandbox     SandboxConfig     `toml:"sandbox"`
	Network     NetworkConfig     `toml:"network"`
	Maintenance MaintenanceConfig `toml:"maintenance"`
	Agents      AgentsConfig      `toml:"agents"`
	Daemon      DaemonConfig      `toml:"daemon"`
	Claude      ClaudeConfig      `toml:"claude"`
	Security    SecurityConfig    `toml:"security"`
	Toolchains  ToolchainsConfig  `toml:"toolchains"`
}

// Canonical [runtime] backend values. msb names the engine project;
// podman and docker name binaries; containers is the OCI engine pool
// (auto-picked). Future microVM engines (e.g. smolvm) slot in without
// renaming.
const (
	BackendContainers = "containers" // any OCI engine, auto-picked
	BackendPodman     = "podman"     // pin podman
	BackendDocker     = "docker"     // pin docker
	BackendMsb        = "msb"        // microsandbox microVMs
)

// RuntimeConfig holds container runtime settings.
type RuntimeConfig struct {
	// Backend is the single isolation knob. Values name the ENGINE, not the
	// technology: "msb" (default; microsandbox microVMs, needs Apple Silicon
	// macOS or Linux with KVM), "containers" (any OCI engine, auto-picked:
	// Apple container > podman > docker), or a pinned OCI binary ("podman",
	// "docker"). Hosts without microVM support fall back to "containers".
	Backend             string `toml:"backend"`
	AutoUpdateCheck     bool   `toml:"auto_update_check"`
	UpdateCheckInterval int    `toml:"update_check_interval"` // seconds
	UpdateChannel       string `toml:"update_channel"`        // stable|beta
	// PrepullImage (phase 4): when true, construct update + first-run init
	// spawn a detached `msb pull` of construct-box:latest so the next
	// ct invocation finds the image already staged. Default true; set
	// false to skip the background pull (e.g. on a metered link).
	PrepullImage bool `toml:"prepull_image"`
	// Telemetry gates LOCAL diagnostic collection for the microVM engine:
	// one structured line per daemon boot (outcome, duration, mount count,
	// host msb + construct versions) under ~/.config/construct-cli/logs/.
	// Offline by design: telemetry never leaves the machine, there are no
	// network calls, and users share log files manually when reporting
	// issues. Default true; set false to stop all telemetry file writes.
	Telemetry bool `toml:"telemetry"`
}

// SandboxConfig holds sandbox options.
type SandboxConfig struct {
	MountHome              bool     `toml:"mount_home"`
	AllowHomeWorkspace     bool     `toml:"allow_home_workspace"`  // Allow mounting host $HOME into /workspace under microvm (dangerous; default false)
	WorkspaceMaxEntries    int      `toml:"workspace_max_entries"` // Max file entries in workspace before confirmation prompt (default: 500000)
	ForwardSSHAgent        bool     `toml:"forward_ssh_agent"`
	PropagateGitIdentity   bool     `toml:"propagate_git_identity"`
	NonRootStrict          bool     `toml:"non_root_strict"`
	PasswordlessSudo       bool     `toml:"passwordless_sudo"` // Free sudo for the guest construct user (default true; false restores the scoped apt/ufw/chown allowlist)
	AllowCustomOverride    bool     `toml:"allow_custom_compose_override"`
	DisableSeccomp         bool     `toml:"disable_seccomp"`
	ExecAsHostUser         bool     `toml:"exec_as_host_user"`
	EnvPassthrough         []string `toml:"env_passthrough"`
	EnvPassthroughPrefixes []string `toml:"env_passthrough_prefixes"`
	Shell                  string   `toml:"shell"`
	ClipboardHost          string   `toml:"clipboard_host"` // Docker bridge hostname; ignored under msb (backend-owned alias)
	SelinuxLabels          string   `toml:"selinux_labels"`
	HostServiceEnv         []string `toml:"host_service_env"`    // ENV=http://localhost:port, rewritten to host.docker.internal
	HostLoopbackPorts      []int    `toml:"host_loopback_ports"` // container 127.0.0.1 ports relayed to host.docker.internal (Chromium-hardcoded *.localhost/localhost traffic)
	SSHPinIdentities       []string `toml:"ssh_pin_identities"`  // host=keyname entries; pin one SSH identity per host to avoid sshd MaxAuthTries when the agent holds many keys
	HostBinaries           []string `toml:"host_binaries"`       // binaries proxied to the host instead of run in-container; see docs/HOST-EXEC.md
	MountSkills            bool     `toml:"mount_skills"`        // Bind-mount host skills source into each supported agent's skills dir (default: true; auto-detects ~/Dev/EstebanForge/AGENTS/skills, ~/AGENTS/skills, ~/.config/construct-cli/skills, $XDG_DATA_HOME/construct/skills). See docs/ARCHITECTURE-DESIGN.md §4.1.
	SkillsReadOnly         bool     `toml:"skills_read_only"`    // Mount skills source read-only (default: true). Set false to allow agents inside the sandbox to author or edit skills (writes flow back to host). Opt-in RW; default is the safe choice.
	SkillsSource           string   `toml:"skills_source"`       // Override the host skills source path; empty = auto-detect. Env var $CONSTRUCT_SKILLS_SOURCE wins over this key.
}

// NetworkConfig holds network allow/block settings.
type NetworkConfig struct {
	Mode           string   `toml:"mode"`
	AllowedDomains []string `toml:"allowed_domains"`
	AllowedIPs     []string `toml:"allowed_ips"`
	BlockedDomains []string `toml:"blocked_domains"`
	BlockedIPs     []string `toml:"blocked_ips"`
	AllowedTCP     []string `toml:"allowed_tcp"` // Explicit host:port destinations for raw non-HTTP TCP tunneling (databases, queues)
}

// EnvVars renders the guest network environment (NETWORK_MODE plus the
// allow/block lists). Lives here because both the network package and the
// runtime package need the identical mapping and neither can import the
// other.
func (n NetworkConfig) EnvVars() []string {
	var env []string
	env = append(env, "NETWORK_MODE="+n.Mode)
	if len(n.AllowedDomains) > 0 {
		env = append(env, "NETWORK_ALLOWED_DOMAINS="+strings.Join(n.AllowedDomains, ","))
	}
	if len(n.AllowedIPs) > 0 {
		env = append(env, "NETWORK_ALLOWED_IPS="+strings.Join(n.AllowedIPs, ","))
	}
	if len(n.BlockedDomains) > 0 {
		env = append(env, "NETWORK_BLOCKED_DOMAINS="+strings.Join(n.BlockedDomains, ","))
	}
	if len(n.BlockedIPs) > 0 {
		env = append(env, "NETWORK_BLOCKED_IPS="+strings.Join(n.BlockedIPs, ","))
	}
	return env
}

// NormalizeNetworkMode validates and canonicalizes network mode names.
// Canonical modes are "allowlist", "open", "internet", and "none".
// Legacy names "strict", "permissive", and "offline" are normalized to their canonical counterparts.
func NormalizeNetworkMode(mode string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(mode))
	switch trimmed {
	case "strict", "allowlist":
		return "allowlist", nil
	case "permissive", "open":
		return "open", nil
	case "internet":
		return "internet", nil
	case "offline", "none":
		return "none", nil
	case "":
		return "allowlist", nil
	default:
		return "", fmt.Errorf("invalid network mode %q: valid modes are allowlist (strict), open (permissive), internet, none (offline)", mode)
	}
}

// MaintenanceConfig holds log cleanup and cache maintenance settings.
type MaintenanceConfig struct {
	CleanupEnabled         bool `toml:"cleanup_enabled"`
	CleanupIntervalSeconds int  `toml:"cleanup_interval_seconds"`
	LogRetentionDays       int  `toml:"log_retention_days"`
	SandboxCacheStaleDays  int  `toml:"sandbox_cache_stale_days"`
}

// AgentsConfig holds per-agent behavior flags.
type AgentsConfig struct {
	YoloAll             bool     `toml:"yolo_all"`
	YoloAgents          []string `toml:"yolo_agents"`
	ClipboardImagePatch bool     `toml:"clipboard_image_patch"`
}

// DaemonConfig holds daemon behavior settings.
type DaemonConfig struct {
	AutoStart          bool     `toml:"auto_start"`           // Auto-start daemon on first agent run (default: true)
	MultiPathsEnabled  bool     `toml:"multi_paths_enabled"`  // Enable multi-path daemon mounts (default: false)
	MountPaths         []string `toml:"mount_paths"`          // Multi-path daemon mount roots (opt-in)
	MaxLearnedRoots    int      `toml:"max_learned_roots"`    // LRU cap on roots.json learned entries (default 16; 0 disables learning)
	IdleStopMinutes    int      `toml:"idle_stop_minutes"`    // Phase 3: stop daemon after N minutes of zero registered sessions (default 45; 0 disables)
	AutoUpdatePackages bool     `toml:"auto_update_packages"` // Run package updates inside the sandbox during the idle window before idle stop (default: true)
}

// ClaudeConfig stores Claude provider configuration.
type ClaudeConfig struct {
	Providers map[string]map[string]string `toml:"cc"`
}

// SecurityConfig holds secret redaction and security settings.
type SecurityConfig struct {
	HideSecrets                bool     `toml:"hide_secrets"`                  // Master switch for hide-secrets workspace redaction mode (default: false)
	HideSecretsMaskStyle       string   `toml:"hide_secrets_mask_style"`       // Mask style: "hash" (default) or "fixed"
	HideSecretsDenyPaths       []string `toml:"hide_secrets_deny_paths"`       // Globs always scanned regardless of heuristics
	HideSecretsAllowPaths      []string `toml:"hide_secrets_allow_paths"`      // Files to NEVER redact (use sparingly! breaks security model)
	HideSecretsPassthroughVars []string `toml:"hide_secrets_passthrough_vars"` // Env vars to never mask (e.g. ["PUBLIC_API_URL"])
	HideSecretsReport          bool     `toml:"hide_secrets_report"`           // Emit session report
	HideGitDir                 bool     `toml:"hide_git_dir"`                  // Hide .git directory in merged view (default true)
}

// ToolchainsConfig holds modular toolchain settings.
type ToolchainsConfig struct {
	AutoFetch bool     `toml:"auto_fetch"` // Auto-fetch detected project toolchains when missing from cache (default: true)
	Always    []string `toml:"always"`     // Toolchains to always load into PATH and guest mounts regardless of project markers
}

// MsbPlatformSupported reports whether this host can run the msb microVM
// backend: Apple Silicon macOS or Linux with /dev/kvm.
func MsbPlatformSupported() bool {
	if runtime.GOOS == "darwin" {
		return runtime.GOARCH == "arm64"
	}
	if runtime.GOOS == "linux" {
		if _, err := os.Stat("/dev/kvm"); err == nil {
			return true
		}
	}
	return false
}

// defaultBackend picks the shipped default for hosts without an explicit
// [runtime] backend: microVMs where the platform supports them (Apple
// Silicon macOS, or Linux with KVM), the OCI engine pool elsewhere.
func defaultBackend() string {
	if MsbPlatformSupported() {
		return BackendMsb
	}
	return BackendContainers
}

// DefaultConfig returns the default configuration values.
func DefaultConfig() Config {
	return Config{
		Runtime: RuntimeConfig{
			Backend:             defaultBackend(),
			AutoUpdateCheck:     true,
			UpdateCheckInterval: 86400,
			UpdateChannel:       "stable",
			PrepullImage:        true,
			Telemetry:           true,
		},
		Sandbox: SandboxConfig{
			MountHome:            false,
			AllowHomeWorkspace:   false,
			WorkspaceMaxEntries:  500000,
			ForwardSSHAgent:      true,
			PropagateGitIdentity: true,
			NonRootStrict:        false,
			PasswordlessSudo:     true,
			AllowCustomOverride:  false,
			ExecAsHostUser:       true,
			MountSkills:          true,
			SkillsReadOnly:       true,
			SkillsSource:         "",
			EnvPassthrough: []string{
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
			},
			EnvPassthroughPrefixes: []string{"CNSTR_"},
			Shell:                  "/bin/bash",
			ClipboardHost:          "",
			SelinuxLabels:          "auto",
			HostLoopbackPorts:      []int{80, 443},
		},
		Network: NetworkConfig{
			Mode: "open",
			AllowedDomains: []string{
				"*.anthropic.com",
				"*.openai.com",
				"*.googleapis.com",
				"api.z.ai",
			},
			AllowedIPs: []string{
				"1.1.1.1/32",
				"8.8.8.8/32",
			},
			BlockedDomains: []string{
				"*.malicious-site.example",
				"*.phishing.attempt.com",
			},
			BlockedIPs: []string{
				"192.168.100.100/32",
				"203.0.113.0/24",
			},
			AllowedTCP: []string{},
		},
		Maintenance: MaintenanceConfig{
			CleanupEnabled:         true,
			CleanupIntervalSeconds: 86400,
			LogRetentionDays:       15,
			SandboxCacheStaleDays:  30,
		},
		Agents: AgentsConfig{
			YoloAll:             false,
			YoloAgents:          []string{},
			ClipboardImagePatch: true,
		},
		Daemon: DaemonConfig{
			AutoStart:          true,
			MultiPathsEnabled:  false,
			MountPaths:         []string{},
			MaxLearnedRoots:    16,
			IdleStopMinutes:    45,
			AutoUpdatePackages: true,
		},
		Security: SecurityConfig{
			HideSecrets:                false,
			HideSecretsMaskStyle:       "hash",
			HideSecretsDenyPaths:       []string{},
			HideSecretsAllowPaths:      []string{},
			HideSecretsPassthroughVars: []string{},
			HideSecretsReport:          true,
			HideGitDir:                 true,
		},
		Toolchains: ToolchainsConfig{
			AutoFetch: true,
			Always:    []string{},
		},
	}
}

// GetConfigDir returns the user config directory path.
func GetConfigDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Unable to determine home directory: %v\n", err)
		os.Exit(1)
	}
	return filepath.Join(homeDir, constants.ConfigDir)
}

// GetContainerDir returns the container template directory path.
func GetContainerDir() string {
	return filepath.Join(GetConfigDir(), "container")
}

// GetLogsDir returns the logs directory path.
func GetLogsDir() string {
	return filepath.Join(GetConfigDir(), "logs")
}

// CreateLogFile creates a log file for build/update operations
func CreateLogFile(operation string) (*os.File, error) {
	logsDir := GetLogsDir()

	// Create logs directory if it doesn't exist
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create logs directory: %w", err)
	}

	// Create log file with timestamp
	timestamp := time.Now().Format("2006-01-02_15-04-05")
	logFileName := fmt.Sprintf("%s_%s.log", operation, timestamp)
	logPath := filepath.Join(logsDir, logFileName)

	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create log file: %w", err)
	}

	return logFile, nil
}

// TeeWriter writes to both stdout and a log file
type TeeWriter struct {
	writers []io.Writer
}

func (t *TeeWriter) Write(p []byte) (n int, err error) {
	for _, w := range t.writers {
		n, err = w.Write(p)
		if err != nil {
			return
		}
	}
	return len(p), nil
}

// Load reads the config file, creating it if necessary
// Returns (config, createdNew, error)
func Load() (*Config, bool, error) {
	configPath := filepath.Join(GetConfigDir(), "config.toml")
	containerDir := GetContainerDir()
	packagesPath := filepath.Join(GetConfigDir(), "packages.toml")

	// Check if any required file is missing
	configMissing := false
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		configMissing = true
	}
	requiredContainerFiles := []string{
		"Dockerfile",
		"entrypoint.sh",
		"entrypoint-hash.sh",
		"update-all.sh",
		"agent-patch.sh",
	}
	for _, filename := range requiredContainerFiles {
		if _, err := os.Stat(filepath.Join(containerDir, filename)); os.IsNotExist(err) {
			configMissing = true
			break
		}
	}
	if _, err := os.Stat(packagesPath); os.IsNotExist(err) {
		configMissing = true
	}

	createdNew := false
	// Run init if any file is missing
	if configMissing {
		ui.InfoLn("Required files missing. Running initialization...")
		if err := Init(); err != nil {
			return nil, false, fmt.Errorf("initialization failed: %w", err)
		}
		createdNew = true
		ui.InfoLn()
	}

	// Note: Migration check is handled separately in main.go before config.Load()
	// to ensure it runs early in the application lifecycle

	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, createdNew, fmt.Errorf("failed to read config file: %w", err)
	}

	config := DefaultConfig()
	if err := toml.Unmarshal(data, &config); err != nil {
		return nil, createdNew, fmt.Errorf("failed to parse config.toml: %w", err)
	}
	config.Runtime.Backend = strings.ToLower(strings.TrimSpace(config.Runtime.Backend))
	normMode, err := NormalizeNetworkMode(config.Network.Mode)
	if err != nil {
		return nil, createdNew, fmt.Errorf("failed to validate network.mode in config.toml: %w", err)
	}
	config.Network.Mode = normMode

	return &config, createdNew, nil
}

// writeFileAtomic writes via temp file + rename so a crash mid-write can
// never leave a truncated config.toml behind.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".config-migrate-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, werr := tmp.Write(data); werr != nil {
		tmp.Close()        //nolint:errcheck // best-effort cleanup
		os.Remove(tmpName) //nolint:errcheck // best-effort cleanup
		return werr
	}
	if cerr := tmp.Chmod(perm); cerr != nil {
		tmp.Close()        //nolint:errcheck // best-effort cleanup
		os.Remove(tmpName) //nolint:errcheck // best-effort cleanup
		return cerr
	}
	if cerr := tmp.Close(); cerr != nil {
		os.Remove(tmpName) //nolint:errcheck // best-effort cleanup
		return cerr
	}
	return os.Rename(tmpName, path)
}

// DefaultWorkspaceMaxEntries is the current shipped default for
// [sandbox] workspace_max_entries. Keep in sync with
// runtime.DefaultWorkspaceEntryBudget (asserted by a runtime test) and the
// value in templates/config.toml.
const DefaultWorkspaceMaxEntries = 500000

// staleSandboxDefaults lists [sandbox] keys whose value equals a default
// shipped by an older release. RunMigrations rewrites exact matches to the
// current value: the template update never touches config.toml, so an old
// shipped default would otherwise pin the old behavior forever (seen live:
// workspace_max_entries stayed at 60000 across the 1.17.8 → 1.17.10 update
// that raised the ceiling). Exact-match only — a value the user chose is
// never rewritten. Add a row when a shipped default changes.
var staleSandboxDefaults = []struct {
	key      string
	from, to int
}{
	// 60000 was the shipped default before the 2026-09-25 research-backed
	// raise (a single modern JS project carries 50-150k files).
	{"workspace_max_entries", 60000, DefaultWorkspaceMaxEntries},
}

var staleSecurityDefaults = []struct {
	key      string
	from, to bool
}{
	// hide_secrets = true was briefly enabled by default in 3.0.0-3.0.2;
	// reset back to false so large/umbrella clones never surprise users.
	{"hide_secrets", true, false},
}

// ResetStaleDefaults rewrites config.toml values that exactly match a stale
// shipped default (see staleSandboxDefaults and staleSecurityDefaults) and returns one formatted
// finding per fixed line ("key from → to"). No printing: callers own the
// output shape (migration banner, doctor table row). Best-effort: callers
// may continue on error — the stale value keeps working until the next
// attempt.
func ResetStaleDefaults() ([]string, error) {
	configPath := filepath.Join(GetConfigDir(), "config.toml")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}
	newText, fixes := migrateStaleDefaults(string(data))
	if len(fixes) == 0 {
		return nil, nil
	}
	if err := writeFileAtomic(configPath, []byte(newText), 0o644); err != nil {
		return nil, fmt.Errorf("failed to write config file: %w", err)
	}
	return formatStaleFixes(fixes), nil
}

// DetectStaleDefaults reports which config lines exactly match a stale
// shipped default, without writing. Doctor warns from these findings;
// repair goes through ResetStaleDefaults so both paths share one rewrite.
func DetectStaleDefaults() ([]string, error) {
	configPath := filepath.Join(GetConfigDir(), "config.toml")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}
	_, fixes := migrateStaleDefaults(string(data))
	return formatStaleFixes(fixes), nil
}

// formatStaleFixes renders fixes as "key from → to" strings.
func formatStaleFixes(fixes []staleFix) []string {
	out := make([]string, 0, len(fixes))
	for _, f := range fixes {
		out = append(out, f.String())
	}
	return out
}

// staleFix describes one rewritten stale-default line, for reporting.
type staleFix struct {
	key      string
	from, to string
}

func (f staleFix) String() string {
	return fmt.Sprintf("%s %s → %s", f.key, f.from, f.to)
}

// migrateStaleDefaults rewrites config lines whose value is an exact stale
// shipped default. Single-line surgery, mirroring migrateLegacyEngineKey:
// every other line, including comments, stays byte-identical. Idempotent:
// current values match no row and are left untouched. Returns the new text
// and one staleFix per rewritten line.
func migrateStaleDefaults(data string) (string, []staleFix) {
	lines := strings.Split(data, "\n")
	section := ""
	type hit struct {
		idx    int
		fix    staleFix
		isInt  bool
		intTo  int
		isBool bool
		boolTo bool
	}
	var hits []hit
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			section = t
			continue
		}
		switch section {
		case "[sandbox]":
			for _, sd := range staleSandboxDefaults {
				if k, v, ok := tomlIntKV(t); ok && k == sd.key && v == sd.from {
					hits = append(hits, hit{
						idx:   i,
						fix:   staleFix{key: sd.key, from: strconv.Itoa(sd.from), to: strconv.Itoa(sd.to)},
						isInt: true,
						intTo: sd.to,
					})
				}
			}
		case "[security]":
			for _, sd := range staleSecurityDefaults {
				if k, v, ok := tomlBoolKV(t); ok && k == sd.key && v == sd.from {
					hits = append(hits, hit{
						idx:    i,
						fix:    staleFix{key: sd.key, from: strconv.FormatBool(sd.from), to: strconv.FormatBool(sd.to)},
						isBool: true,
						boolTo: sd.to,
					})
				}
			}
		}
	}
	if len(hits) == 0 {
		return data, nil
	}
	for _, h := range hits {
		if h.isInt {
			lines[h.idx] = rewriteIntValue(lines[h.idx], h.intTo)
		} else if h.isBool {
			lines[h.idx] = rewriteBoolValue(lines[h.idx], h.boolTo)
		}
	}
	fixes := make([]staleFix, 0, len(hits))
	for _, h := range hits {
		fixes = append(fixes, h.fix)
	}
	return strings.Join(lines, "\n"), fixes
}

// rewriteIntValue replaces the first integer token after the `=` in a TOML
// line, preserving key spacing and any inline comment.
func rewriteIntValue(raw string, to int) string {
	eq := strings.Index(raw, "=")
	if eq < 0 {
		return raw
	}
	rest := raw[eq+1:]
	start := -1
	for i := 0; i < len(rest); i++ {
		if rest[i] >= '0' && rest[i] <= '9' {
			start = i
			break
		}
	}
	if start < 0 {
		return raw
	}
	end := start
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	return raw[:eq+1] + rest[:start] + strconv.Itoa(to) + rest[end:]
}

// rewriteBoolValue replaces the first boolean token after the `=` in a TOML
// line, preserving key spacing and any inline comment.
func rewriteBoolValue(raw string, to bool) string {
	eq := strings.Index(raw, "=")
	if eq < 0 {
		return raw
	}
	rest := raw[eq+1:]
	toStr := strconv.FormatBool(to)
	for _, target := range []string{"true", "false"} {
		if idx := strings.Index(rest, target); idx >= 0 {
			return raw[:eq+1] + rest[:idx] + toStr + rest[idx+len(target):]
		}
	}
	return raw
}

// tomlBoolKV parses a `key = true/false` line with optional trailing comment.
func tomlBoolKV(trimmed string) (key string, value bool, ok bool) {
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", false, false
	}
	eq := strings.Index(trimmed, "=")
	if eq < 0 {
		return "", false, false
	}
	key = strings.TrimSpace(trimmed[:eq])
	rest := strings.TrimSpace(trimmed[eq+1:])
	if commentIdx := strings.Index(rest, "#"); commentIdx >= 0 {
		rest = strings.TrimSpace(rest[:commentIdx])
	}
	if rest == "true" {
		return key, true, true
	}
	if rest == "false" {
		return key, false, true
	}
	return "", false, false
}

// tomlIntKV parses a `key = 123` line with optional trailing comment.
// Comment lines and non-integer values are rejected.
func tomlIntKV(trimmed string) (key string, value int, ok bool) {
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", 0, false
	}
	eq := strings.Index(trimmed, "=")
	if eq < 0 {
		return "", 0, false
	}
	key = strings.TrimSpace(trimmed[:eq])
	rest := strings.TrimSpace(trimmed[eq+1:])
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return "", 0, false
	}
	v, err := strconv.Atoi(rest[:end])
	if err != nil {
		return "", 0, false
	}
	return key, v, true
}

// Save writes the config back to config.toml
func (c *Config) Save() error {
	configDir := GetConfigDir()
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}
	configPath := filepath.Join(configDir, "config.toml")

	data, err := toml.Marshal(c)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := os.WriteFile(configPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}

	return nil
}

// Init creates the config directory and template files.
func Init() error {
	configPath := GetConfigDir()
	containerDir := GetContainerDir()

	// Helper to create file with gum spinner
	createFile := func(path string, content []byte, perm os.FileMode) error {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			if removeErr := os.RemoveAll(path); removeErr != nil {
				return fmt.Errorf("failed to replace directory %s with file: %w", filepath.Base(path), removeErr)
			}
		} else if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to stat %s: %w", filepath.Base(path), err)
		}

		if _, err := os.Stat(path); os.IsNotExist(err) {
			if ui.GumAvailable() {
				// Use gum spinner for creating file
				var createErr error
				ui.GumSpinner(fmt.Sprintf("Creating %s...", filepath.Base(path)), func() []string {
					if err := os.WriteFile(path, content, perm); err != nil {
						createErr = err
						return []string{fmt.Sprintf("Error creating %s: %v", filepath.Base(path), err)}
					}
					return []string{fmt.Sprintf("Created: %s", path)}
				})
				return createErr
			}
			if err := os.WriteFile(path, content, perm); err != nil {
				return fmt.Errorf("failed to write %s: %w", filepath.Base(path), err)
			}
		} else {
			if !ui.GumAvailable() {
				ui.InfoF("⊗ Exists:  %s\n", path)
			}
		}
		return nil
	}

	// Create directories
	dirs := []string{
		configPath,
		containerDir,
		filepath.Join(configPath, "home"),
	}

	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			if ui.GumAvailable() {
				ui.GumError(fmt.Sprintf("Failed to create directory %s: %v", dir, err))
			} else {
				fmt.Fprintf(os.Stderr, "Error: Failed to create directory %s: %v\n", dir, err)
			}
			return fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	// Create files using helper
	files := []struct {
		path    string
		content []byte
		perm    os.FileMode
	}{
		{filepath.Join(containerDir, "Dockerfile"), []byte(templates.Dockerfile), 0644},
		{filepath.Join(containerDir, "docker-compose.yml"), []byte(templates.DockerCompose), 0644},
		{filepath.Join(containerDir, "entrypoint.sh"), []byte(templates.Entrypoint), 0755},
		{filepath.Join(containerDir, "entrypoint-hash.sh"), []byte(templates.EntrypointHash), 0755},
		{filepath.Join(containerDir, "update-all.sh"), []byte(templates.UpdateAll), 0755},
		{filepath.Join(containerDir, "agent-patch.sh"), []byte(templates.AgentPatch), 0755},
		{filepath.Join(containerDir, "clipper"), []byte(templates.Clipper), 0755},
		{filepath.Join(containerDir, "clipboard-x11-sync.sh"), []byte(templates.ClipboardX11Sync), 0755},
		{filepath.Join(containerDir, "osascript"), []byte(templates.Osascript), 0755},
		{filepath.Join(configPath, "config.toml"), []byte(templates.Config), 0644},
		{filepath.Join(configPath, "packages.toml"), []byte(templates.Packages), 0644},
	}

	for _, f := range files {
		if err := createFile(f.path, f.content, f.perm); err != nil {
			return err
		}
	}

	if ui.GumAvailable() {
		ui.GumSuccess("The Construct initialized successfully!")
		cmd := ui.GetGumCommand("style", "--foreground", "242", fmt.Sprintf("Config directory: %s", configPath))
		cmd.Stdout = os.Stdout
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to render config path: %v\n", err)
		}
	} else {
		ui.InfoLn("\nThe Construct initialized successfully!")
		ui.InfoF("Config directory: %s\n", configPath)
	}

	// Set initial version for new installations
	// This allows future migrations to detect version changes
	SetInitialVersion()

	// Set initial packages template hash
	pkgHash := sha256.Sum256([]byte(templates.Packages))
	SetPackagesTemplateHash(hex.EncodeToString(pkgHash[:]))

	// Set initial per-template hashes (used by migration system)
	SetInitialTemplateHashes()

	return nil
}

// SetInitialVersion writes the current version to .version file
// This is called during initial setup to track the installed version
func SetInitialVersion() {
	versionPath := filepath.Join(GetConfigDir(), ".version")
	if err := os.WriteFile(versionPath, []byte(constants.Version+"\n"), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to write version file: %v\n", err)
	}
}

// SetPackagesTemplateHash writes the SHA256 hash of the packages template
func SetPackagesTemplateHash(hash string) {
	hashPath := filepath.Join(GetConfigDir(), ".packages_template_hash")
	if err := os.WriteFile(hashPath, []byte(hash+"\n"), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to write packages template hash: %v\n", err)
	}
}

// SetInitialTemplateHashes writes the per-template hash file for a fresh install.
// Single source of truth: template tier lists live in the templates package.
func SetInitialTemplateHashes() {
	all := make(map[string]string)
	for name, content := range templates.ImageTierTemplates {
		h := sha256.Sum256([]byte(content))
		all[name] = hex.EncodeToString(h[:])
	}
	for name, content := range templates.SoftTierTemplates {
		h := sha256.Sum256([]byte(content))
		all[name] = hex.EncodeToString(h[:])
	}

	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to marshal template hashes: %v\n", err)
		return
	}

	hashPath := filepath.Join(GetConfigDir(), ".template_hashes")
	if err := os.WriteFile(hashPath, append(data, '\n'), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to write template hashes: %v\n", err)
	}
}

// GetDefaultPackages returns the default packages.toml template content
func GetDefaultPackages() string {
	return templates.Packages
}

// FormatTomlStringSlice formats a slice of strings as a single-line TOML array.
func FormatTomlStringSlice(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// SetToolchainsAlways updates the `always = [...]` entry under `[toolchains]` in configPath,
// preserving all surrounding comments and formatting.
func SetToolchainsAlways(configPath string, always []string) error {
	if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			content := fmt.Sprintf("[toolchains]\nalways = %s\n", FormatTomlStringSlice(always))
			return writeFileAtomic(configPath, []byte(content), 0644)
		}
		return err
	}

	lines := strings.Split(string(data), "\n")
	section := ""
	toolchainSectionIdx := -1
	alwaysStartIdx := -1
	alwaysEndIdx := -1

	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		cleanHeader := strings.TrimSpace(strings.Split(raw, "#")[0])
		if strings.HasPrefix(cleanHeader, "[") && strings.HasSuffix(cleanHeader, "]") {
			section = cleanHeader
			if section == "[toolchains]" {
				toolchainSectionIdx = i
			}
			continue
		}
		if section == "[toolchains]" && alwaysStartIdx == -1 {
			trimmed := strings.TrimSpace(raw)
			parts := strings.SplitN(trimmed, "=", 2)
			if len(parts) == 2 && strings.TrimSpace(parts[0]) == "always" {
				alwaysStartIdx = i
				alwaysEndIdx = i
				val := strings.TrimSpace(strings.Split(parts[1], "#")[0])
				bracketCount := strings.Count(val, "[") - strings.Count(val, "]")
				for j := i + 1; bracketCount > 0 && j < len(lines); j++ {
					lineContent := strings.TrimSpace(strings.Split(lines[j], "#")[0])
					bracketCount += strings.Count(lineContent, "[") - strings.Count(lineContent, "]")
					alwaysEndIdx = j
				}
				i = alwaysEndIdx
			}
		}
	}

	newLine := fmt.Sprintf("always = %s", FormatTomlStringSlice(always))

	if alwaysStartIdx != -1 {
		newLines := make([]string, 0, len(lines)-(alwaysEndIdx-alwaysStartIdx))
		newLines = append(newLines, lines[:alwaysStartIdx]...)
		newLines = append(newLines, newLine)
		newLines = append(newLines, lines[alwaysEndIdx+1:]...)
		lines = newLines
	} else if toolchainSectionIdx != -1 {
		insertIdx := toolchainSectionIdx + 1
		newLines := make([]string, 0, len(lines)+1)
		newLines = append(newLines, lines[:insertIdx]...)
		newLines = append(newLines, newLine)
		newLines = append(newLines, lines[insertIdx:]...)
		lines = newLines
	} else {
		lines = append(lines, "", "[toolchains]", newLine)
	}

	result := strings.Join(lines, "\n")
	return writeFileAtomic(configPath, []byte(result), 0644)
}
