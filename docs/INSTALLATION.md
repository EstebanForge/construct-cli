# Installation Guide

Detailed installation instructions for The Construct CLI across different platforms and environments.

## Table of Contents

- [Quick Install](#quick-install)
- [Platform-Specific Installation](#platform-specific-installation)
  - [macOS](#macos)
  - [Linux](#linux)
  - [Windows (WSL)](#windows-wsl)
- [Installation Methods](#installation-methods)
  - [Homebrew](#homebrew)
  - [One-Line Script](#one-line-script)
  - [mise](#mise)
  - [Manual Binary](#manual-binary)
- [Post-Installation](#post-installation)
  - [First Run Setup](#first-run-setup)
  - [Container Runtime Setup](#container-runtime-setup)
  - [Verification](#verification)
- [Troubleshooting](#troubleshooting)
  - [Common Issues](#common-issues)
  - [Platform-Specific Problems](#platform-specific-problems)
- [Uninstallation](#uninstallation)

## Quick Install

### Fastest Method (Recommended)

```bash
curl -fsSL https://raw.githubusercontent.com/EstebanForge/construct-cli/main/scripts/install.sh | bash
```

This will:
1. Download the latest binary for your platform
2. Install to `/usr/local/bin`
3. Print the `construct sys image init` follow-up command

### Alternative: Homebrew

```bash
brew install EstebanForge/tap/construct-cli
```

## Platform-Specific Installation

### macOS

#### Requirements

- **macOS 26+** for the native container runtime (the gate `construct` enforces)
- **macOS 13+** supported with Docker Desktop or OrbStack
- **Homebrew** (optional, for easier updates)

#### Isolation Backend Options

**Default: MicroVM isolation (`msb`)**
- Nothing to install: release builds ship a version-matched microsandbox runtime embedded in the binary
- Runs sandboxes with dedicated Linux guest kernels via Apple Hypervisor.framework (Apple Silicon)
- Selected automatically on Apple Silicon Macs; no config change needed

**Alternative: Native Container Runtime (macOS 26+)**
- Built into macOS
- No additional software required
- Auto-detected when the microVM backend is unavailable (Intel Macs)
- Select with `backend = "containers"` in `[runtime]`

**Alternative: Docker Desktop**
- Download from [docker.com](https://www.docker.com/products/docker-desktop/)
- Start Docker Desktop before running Construct
- Works on macOS 13+

**Alternative: OrbStack**
- Download from [orbstack.dev](https://orbstack.dev/)
- Lightweight alternative to Docker Desktop
- Auto-detected if available

#### Installation Steps

```bash
# Using install script (recommended)
curl -fsSL https://raw.githubusercontent.com/EstebanForge/construct-cli/main/scripts/install.sh | bash

# Or using Homebrew
brew install EstebanForge/tap/construct-cli

# Verify installation
construct version
```

### Linux

#### Requirements

- **Linux kernel 5.15+** recommended
- **KVM** (`/dev/kvm`) for the default microVM backend, or **Podman**/Docker for the OCI backend
- **Systemd** for service management (optional)

#### Isolation Backend Setup

**Default: MicroVM isolation (`msb`)**

```bash
# Ensure KVM access (/dev/kvm)
sudo usermod -aG kvm $USER

# Log out and back in for group changes to take effect
```

Nothing else to install: release builds ship the microsandbox runtime embedded in the binary, and the sandbox image pulls from GHCR on first use.

**Alternative: Podman**

```bash
# Install Podman (Ubuntu/Debian)
sudo apt update
sudo apt install -y podman

# Enable user namespaces
echo "user.max_user_namespaces=15000" | sudo tee -a /etc/sysctl.conf
sudo sysctl -p

# Configure subuid/subgid for your user
sudo usermod --add-subuids --range 100000-165535 $USER
sudo usermod --add-subgids --range 100000-165535 $USER
```

**Alternative: Docker**

```bash
# Install Docker (Ubuntu/Debian)
curl -fsSL https://get.docker.com | sh
sudo usermod -aG docker $USER

# Log out and back in for group changes to take effect
```

#### Installation Steps

```bash
# Download and install
curl -fsSL https://raw.githubusercontent.com/EstebanForge/construct-cli/main/scripts/install.sh | bash

# Or build from source (if you prefer)
go install github.com/EstebanForge/construct-cli/cmd/construct@latest
```

### Windows (WSL)

#### Requirements

- **Windows 11** or Windows 10 with WSL2 enabled
- **Ubuntu WSL** or other Debian-based distro
- Follow Linux installation instructions within WSL

#### WSL2 Setup

```powershell
# In PowerShell (Admin)
wsl --install
wsl --set-default-version 2
```

Then follow the Linux installation instructions inside WSL.

## Installation Methods

### Homebrew

**macOS & Linux**

```bash
# Add tap and install
brew install EstebanForge/tap/construct-cli

# Update to latest version
brew upgrade construct-cli

# Uninstall
brew uninstall construct-cli
```

### One-Line Script

**Universal (Bash/Zsh)**

```bash
curl -fsSL https://raw.githubusercontent.com/EstebanForge/construct-cli/main/scripts/install.sh | bash
```

**Script options:**

```bash
# Install specific version (env var, no flags)
curl -fsSL https://raw.githubusercontent.com/EstebanForge/construct-cli/main/scripts/install.sh | VERSION=2.0.0 bash

# Install to custom directory
curl -fsSL https://raw.githubusercontent.com/EstebanForge/construct-cli/main/scripts/install.sh | INSTALL_DIR=~/local/bin bash

# Install beta version
curl -fsSL https://raw.githubusercontent.com/EstebanForge/construct-cli/main/scripts/install.sh | CHANNEL=beta bash
```

### mise

**macOS & Linux**

```bash
# Install globally (or drop -g to pin per-project)
mise use -g github:EstebanForge/construct-cli

# Update to the latest release
mise upgrade github:EstebanForge/construct-cli

# Uninstall
mise uninstall github:EstebanForge/construct-cli
```

mise resolves the GitHub release assets directly (per-platform zip archives, no tap or plugin needed). New releases appear once they age past mise's `minimum_release_age` supply-chain guard.

### Manual Binary Download

**Direct download**

```bash
# Resolve the latest tag and download the archive for your platform
VERSION=$(curl -fsSL https://api.github.com/repos/EstebanForge/construct-cli/releases/latest | grep -o '"tag_name": *"[^"]*"' | cut -d'"' -f4)
curl -fsSLO "https://github.com/EstebanForge/construct-cli/releases/download/${VERSION}/construct-linux-amd64-${VERSION}.zip"
unzip -o "construct-linux-amd64-${VERSION}.zip"
chmod +x construct-linux-amd64
sudo mv construct-linux-amd64 /usr/local/bin/construct
```

**Available platforms** (asset name pattern `construct-<platform>-<version>.zip`, binary inside `construct-<platform>`):
- `linux-amd64`
- `linux-arm64`
- `darwin-amd64` (macOS Intel)
- `darwin-arm64` (macOS Apple Silicon)

## Post-Installation

### First Run Setup

After installation, run the first-time setup:

```bash
construct sys image init
```

This will:
1. Create configuration directory: `~/.config/construct-cli/`
2. Generate default `config.toml`
3. Pull or build the sandbox image (first run only; the microVM backend pulls `construct-box` from GHCR)
4. Agents ship baked in the image at `/usr/local/bin`; user-tier packages from `packages.toml` install into the home directory
5. Create `ct` alias if possible

### Container Runtime Setup

#### Verify Runtime Detection

```bash
construct sys doctor
```

Expected output:
```
✓ Runtime backend: msb (or containers / podman / docker)
✓ Configuration: ~/.config/construct-cli
✓ Image: construct-box present (microvm) / built (docker)
✓ Agents: installed
```

Exact check names and statuses vary by backend; `construct sys doctor --json` gives the machine-readable report.

#### Manual Runtime Configuration

If auto-detection fails, specify runtime explicitly:

```toml
# ~/.config/construct-cli/config.toml
[runtime]
backend = "podman"  # or "msb" (default), "containers", "docker"
```

### Verification

Test your installation:

```bash
# Check version
construct version

# Run a simple agent command
construct claude "Say hello"

# Check system health
construct sys doctor
```

## Troubleshooting

### Common Issues

#### "No container runtime found"

**Solution**: Install a container runtime

```bash
# macOS: Install Docker Desktop or use the native runtime (macOS 26+)
# Linux: Install Podman or Docker
```

#### "Permission denied" when running construct

**Solution**: Check binary permissions

```bash
chmod +x /usr/local/bin/construct
```

#### "construct: command not found"

**Solution**: Verify installation path

```bash
# Check if construct is in PATH
which construct

# If not found, add to PATH or use full path
export PATH=$PATH:/usr/local/bin
```

### Platform-Specific Problems

#### macOS: native runtime requires macOS 26

The built-in container runtime gate needs macOS 26 or later; on older macOS, install Docker Desktop or OrbStack.

```bash
# Install OrbStack (lightweight)
brew install --cask orbstack
```

#### Linux: "user namespaces not enabled"

**Solution**: Enable user namespaces

```bash
echo "user.max_user_namespaces=15000" | sudo tee -a /etc/sysctl.conf
sudo sysctl -p
```

#### Linux: "Cannot connect to Podman socket"

**Solution**: Start Podman service

```bash
# Systemd systems
sudo systemctl start podman
sudo systemctl enable podman

# Or use rootless podman
podman system service start
```

#### WSL: "Container commands not working"

**Solution**: Ensure WSL2 is enabled

```powershell
# In PowerShell (Admin)
wsl --set-default-version 2
```

## Uninstallation

### Remove Construct Binary

```bash
# If installed via script
sudo rm /usr/local/bin/construct

# If installed via Homebrew
brew uninstall construct-cli

# If installed via go install
rm ~/go/bin/construct
```

### Remove Configuration and Data

```bash
# Remove config directory
rm -rf ~/.config/construct-cli

# Legacy engine volumes (only exist on installs from before the baked image;
# current state lives in ~/.config/construct-cli/home and does not need manual cleanup)
docker volume rm construct-agents 2>/dev/null
docker volume rm construct-packages 2>/dev/null
podman volume rm construct-agents 2>/dev/null
podman volume rm construct-packages 2>/dev/null
```

### Remove Host Aliases

```bash
# Remove aliases installed by Construct
construct sys aliases --uninstall

# Or manually remove from shell config
# Edit ~/.bashrc, ~/.zshrc, etc. and remove construct/ct aliases
```

## Next Steps

After installation:

1. **Read the [Configuration Guide](CONFIGURATION.md)** to customize Construct
2. **Check out [Security Guide](SECURITY.md)** for hardening your setup
3. **Explore [Providers Guide](PROVIDERS.md)** to use custom Claude endpoints
4. **See [Examples](QUICK-REFERENCE.md#common-examples)** for common workflows

## Getting Help

- **Documentation**: See [docs/](../) for full documentation
- **Issues**: Report at [GitHub Issues](https://github.com/EstebanForge/construct-cli/issues)
- **Discussions**: Join [GitHub Discussions](https://github.com/EstebanForge/construct-cli/discussions)
