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

The first command is a discovery pointer. The second prints the canonical skill; the third writes `SKILL.md` into a new directory, without installing it or overwriting an existing directory.
