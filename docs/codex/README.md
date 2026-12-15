# Codex

Codex takes development skills from the private [agent-skills](https://github.com/aimuzov/agent-skills) marketplace and uses Claude-Mem with the Codex provider for memory. Codex checks commit messages through thinks-mcp before committing. Review hook trust in Codex.

`home/dot_codex/modify_private_config.toml` keeps the rest of `~/.codex/config.toml` as Codex writes it and enforces only the `agent-skills` marketplace, the enabled `core@agent-skills` plugin, the disabled `ecc@ecc` plugin and the top-level `suppress_unstable_features_warning = true`. The `server` plugin is for the server only and stays off on the Mac. The missing warning flag goes on top of the file and missing tables are appended as text. If an enforced key already holds another value, or a text edit misses, the template rewrites the whole file from the parsed config, which drops comments and Codex formatting.

Claude Code gets the same skills: `home/dot_claude/modify_settings.json` adds the `aimuzov-skills` marketplace and enables `core@aimuzov-skills` in `~/.claude/settings.json`.
