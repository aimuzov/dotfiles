# Codex

Codex берёт навыки для работы из приватного маркетплейса [agent-skills](https://github.com/aimuzov/agent-skills) и использует claude-mem с провайдером Codex для памяти. Перед коммитом Codex проверяет сообщение через thinks-mcp. Доверие к хукам выдаётся в Codex.

`home/dot_codex/modify_private_config.toml` оставляет `~/.codex/config.toml` таким, каким его пишет Codex, и следит только за маркетплейсом `agent-skills`, включённым плагином `core@agent-skills`, выключенным `ecc@ecc` и ключом верхнего уровня `suppress_unstable_features_warning = true`. Плагин `server` нужен только серверу, на Mac он не подключается. Недостающий флаг предупреждения встаёт в начало файла, недостающие таблицы дописываются в конец. Если в нужном ключе уже другое значение или текстовая правка промахнулась, шаблон перезаписывает файл целиком из разобранного конфига, и комментарии с форматированием Codex теряются.

Claude Code получает те же навыки: `home/dot_claude/modify_settings.json` добавляет в `~/.claude/settings.json` маркетплейс `aimuzov-skills` и включает `core@aimuzov-skills`.
