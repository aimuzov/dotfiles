# Dotfiles

<p>
<img src="https://img.shields.io/badge/platform-macos-lightgrey?logo=apple" alt="Platform" />
<a href="https://www.chezmoi.io/"><img src="https://img.shields.io/badge/managed%20by-chezmoi-yellow?logo=chezmoi" alt="Chezmoi" /></a>
<a href="https://github.com/aimuzov/dotfiles/commits"><img src="https://img.shields.io/github/last-commit/aimuzov/dotfiles?color=orange" alt="Last commit" /></a>
<a href="https://github.com/aimuzov/dotfiles/blob/main/LICENSE"><img src="https://img.shields.io/github/license/aimuzov/dotfiles?color=blue" alt="License" /></a>
<a href="https://github.com/aimuzov/dotfiles/stargazers"><img src="https://img.shields.io/github/stars/aimuzov/dotfiles?color=gray" alt="GitHub stars" /></a>
</p>

> ⚠️ **Note**: This documentation is under development and may be incomplete or contain inaccuracies. Structure and content are subject to change.
>
> [🇷🇺 Русская версия](README.ru.md)

My personal macOS configuration managed with [chezmoi](https://www.chezmoi.io/).

## Table of Contents

- [Installation](#installation)
- [Checks](#checks)
- [Tools Used](#tools-used)
- [Repository Structure](#repository-structure)
- [Useful Links](#useful-links)

## Installation

### First Boot

To set up the environment, run the following commands:

```sh
# Install Xcode Command Line Tools
xcode-select --install

# Install Homebrew
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/master/install.sh)"

# Install essential tools
brew install mise fish
brew install --cask keepassxc

# Install and initialize chezmoi
mise install ubi:twpayne/chezmoi
$(mise where ubi:twpayne/chezmoi)/bin/chezmoi init --apply aimuzov
```

## Checks

From the repository root, review and trust `mise.toml` with `mise trust`, then
run `mise run check` for lint and tests. Mise installs the pinned tools each
task needs. CI uses mise 2026.12.10 and runs the same individual checks.

| Command | Scope |
| --- | --- |
| `mise run test` | Orca, Rex and Claude Attribution tests with race detection and coverage |
| `mise run lint:go` | Go vet for all three helpers |
| `mise run lint:shell` | Fish syntax and ShellCheck warnings and errors under `home/` |
| `mise run lint:markdown` | Markdown files using `.markdownlint.yml` |
| `mise run lint:lua` | StyLua format check under `home/` using the Neovim config |
| `mise run lint` | All linters |

Use macOS with Xcode Command Line Tools and `/usr/bin/sqlite3` for the Go
checks and the full suite. Claude Attribution relies on Darwin file metadata.
CI runs the other linters on Ubuntu, splitting `lint:shell` into `lint:fish`
and `lint:shellcheck` and reporting ShellCheck findings inline on pull requests.

Locally and in CI, ShellCheck prints script warnings without blocking the
check. Script errors, diagnostics in ShellCheck configuration files, and
failures to run the tools or read scripts fail the check.

The shell, Markdown and Lua tasks include tracked and non-ignored untracked
files in this repository. They skip submodule contents and chezmoi templates
ending in `.tmpl`. Use `mise run --continue-on-error check` to see all failures.

## Tools Used

### System Tools

- [kumiko](docs/kumiko/README.md) - own tiling window manager: workspaces, hotkeys, status bar, window borders and vim modes in one app
- [Karabiner](https://karabiner-elements.pqrs.org) - keyboard customization and complex rules

### Terminal and Editors

- [WezTerm](https://wezfurlong.org/wezterm) - modern terminal emulator
- [Ghostty](https://github.com/mitchellh/ghostty) - minimal terminal emulator
- [neovim](https://github.com/neovim/neovim) - enhanced Vim
- [LazyGit](https://github.com/jesseduffield/lazygit) - Git TUI
- [Visual Studio Code](https://code.visualstudio.com/) - popular code editor
- [Cursor](https://cursor.sh/) - modern code editor with AI assistant

### Orca

Run `mise run orca:export` from the repository root to refresh the preferences
listed in [tools/orca/settings.json](tools/orca/settings.json) from the active
local or cloud-linked profile. The helper reads the database and its WAL into
a private temporary directory and removes the copy after export. Retry if Orca
changes the database during the copy.

The same command exports global and macOS shortcut overrides from
`~/.orca/keybindings.json` to `home/dot_orca/keybindings.json` when present.
Review both files before committing. The chezmoi script skips cloud-linked
profile settings. To restore local settings, launch Orca once, quit Orca and
orcad, then run `chezmoi apply`. Chezmoi restores the shortcuts file separately
when it exists in the source tree.

Orca manages `~/.orca/agent-hooks/` and `claude-theme-sync.json` itself.
Restore bots and their memory separately from a private `orca-memory` backup.
Dotfiles never provision `bot.json` or copy the bots directory.

### Rex

On macOS, quit Rex before running `chezmoi apply`. The script runs when
[tools/rex/settings.json](tools/rex/settings.json) or `tools/rex/main.go` changes. It uses Go from
mise and writes only changed, listed keys with `defaults write` in
`com.superlogical.rex`. Missing JSON keys stay untouched. The custom theme
list is one key and replaces the local list. No Lua file is needed.

After changing Rex preferences, quit Rex and run `mise run rex:export`
from this repository. Review `tools/rex/settings.json` before committing.
The file includes both Catppuccin palettes, terminal and interface settings,
and the Fish startup command. That command requires mise at
`/opt/homebrew/bin/mise`. Review new commands and theme sources in
`tools/rex/main.go` before allowing them. The exporter excludes servers,
sessions, SSH, window geometry, updater state and local paths.

Run `go test -race -cover ./tools/rex/*.go` on macOS to check round trips
in a temporary preferences domain.

## Repository Structure

```text
.
├── README.md                # Main documentation
├── .chezmoi.toml.tmpl      # Chezmoi configuration template
├── .chezmoiignore          # Ignored files for chezmoi
├── .chezmoiscripts/        # Chezmoi automation scripts
├── .chezmoiexternals/      # Chezmoi external dependencies
├── .commitlintrc.js        # Commit rules
├── .gitignore              # Git ignored files
├── .repro/                 # Repro configuration
├── dot_bin/                # User scripts
├── dot_config/             # Configuration files
│   ├── asdf/               # Version manager (legacy)
│   ├── bat/                # Enhanced cat
│   ├── fish/               # Fish shell configuration
│   ├── git/                # Git settings
│   ├── ghostty/            # Terminal emulator
│   ├── homebrew/           # Package manager (Brewfile)
│   ├── karabiner/          # Key remapping
│   ├── kumiko/             # Window manager
│   ├── lazygit/            # Git TUI
│   ├── matterhorn/         # Mattermost client
│   ├── mise/               # Version manager
│   ├── npm/                # Node package manager
│   ├── nvim/               # Neovim editor
│   ├── oh-my-posh/         # Prompt customization
│   ├── raycast/            # Launcher
│   ├── stylus/             # Browser styles
│   ├── vim/                # Vim editor
│   ├── wezterm/            # Terminal emulator
│   ├── yazi/               # File manager
│   ├── zed/                # Code editor
│   └── zsh/                # Zsh shell configuration
├── dot_default-gems        # Ruby gems
├── dot_gitconfig           # Global git settings
├── dot_hushlogin           # Disable login message
├── dot_mise.toml           # Mise configuration
├── dot_ssh/                # SSH configuration
├── dot_zshenv              # Environment variables
├── dot_zshrc.tmpl          # Zsh configuration template
├── package.json            # Node.js dependencies
├── private_dot_gnupg/      # Private keys
├── private_dot_npmrc.tmpl  # NPM configuration template
├── private_dot_zrok/       # Private zrok settings
└── private_Library/        # Private macOS settings
```

### Configuration Documentation

Detailed documentation is available in the [docs/](docs/) directory with both English and Russian versions:

- [Overview & Architecture](docs/OVERVIEW.md) - Complete system documentation
- [Chezmoi Scripts](docs/chezmoiscripts/README.md) - Setup automation
- [Fish Shell](docs/fish/README.md) ([RU](docs/fish/README.ru.md)) - Shell configuration
- [Git](docs/git/README.md) ([RU](docs/git/README.ru.md)) - Git settings and KeePassXC integration
- [kumiko](docs/kumiko/README.md) ([RU](docs/kumiko/README.ru.md)) - Window manager, hotkeys, bar and borders
- [LazyGit](docs/lazygit/README.md) ([RU](docs/lazygit/README.ru.md)) - Git TUI configuration
- [Mise](docs/mise/README.md) ([RU](docs/mise/README.ru.md)) - Tool version manager
- [Neovim](docs/nvim/README.md) - Editor configuration
- [Oh My Posh](docs/oh-my-posh/README.md) ([RU](docs/oh-my-posh/README.ru.md)) - Prompt customization
- [Yazi](docs/yazi/README.md) ([RU](docs/yazi/README.ru.md)) - File manager

## Useful Links

- [macos-defaults.com](https://macos-defaults.com/) - macOS settings reference
- [chezmoi.io](https://www.chezmoi.io/) - chezmoi documentation

## Repository Activity

![Repo Activity](https://repobeats.axiom.co/api/embed/5f836ec617e98ecfa2c81e02c79aaa806f7bc42e.svg "Repobeats analytics image")
