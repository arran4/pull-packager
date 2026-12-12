---
title: Agent skill
weight: 45
---

The [Pull Packager agent skill](https://github.com/arran4/pull-packager/blob/main/skills/pull-packager/SKILL.md) is a publicly readable integration checklist for producer and receiver setup, migration and safe publication. Read it directly before installing or executing any CLI. Use the documentation for configuration and platform-specific details.

After installing a release containing the CLI skill commands:

~~~sh
pull-packager skill
pull-packager hydrate skill
pull-packager hydrate skill --output ./pull-packager-skill
~~~

The first command points to hydration. The second prints the canonical skill. The third writes `SKILL.md` into a new directory of your choice.

To install the bundled skill, run from your project root or select user scope explicitly.

~~~sh
pull-packager skill install
pull-packager skill install --scope user --agent claude
~~~

Project scope starts from your working directory. User scope starts from your home directory. Each command creates `pull-packager/SKILL.md` under the selected location and prints the full installation directory.

| `--agent` | Project location | User location |
| --- | --- | --- |
| `common` (default), `codex` | `.agents/skills/` | `~/.agents/skills/` |
| `claude` | `.claude/skills/` | `~/.claude/skills/` |
| `copilot` | `.github/skills/` | `~/.copilot/skills/` |
| `cursor` | `.cursor/skills/` | `~/.cursor/skills/` |

Export and installation use the same bundled file, work offline, and require a new destination directory. Review any existing skill before removing or moving it.
