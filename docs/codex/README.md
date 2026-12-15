# Codex

Codex takes development skills from the private [agent-skills](https://github.com/aimuzov/agent-skills) marketplace and uses Claude-Mem with the Codex provider for memory. Codex checks commit messages through thinks-mcp before committing. Review hook trust in Codex.

`home/dot_codex/modify_private_config.toml` keeps the rest of `~/.codex/config.toml` as Codex writes it and enforces only the `agent-skills` marketplace, the enabled `core@agent-skills` plugin and the disabled `ecc@ecc` plugin. The `server` plugin is for the server only and stays off on the Mac.

Claude Code gets the same skills: `home/dot_claude/modify_settings.json` adds the `aimuzov-skills` marketplace and enables `core@aimuzov-skills` in `~/.claude/settings.json`.
