# 03-hermes-memory - Cross-Session Memory & Skill Routing

This directory houses persistent skills and memory configuration for the Hermes Agent. Each skill is a self-contained YAML + markdown bundle that the agent can load on demand. Understanding how memory and skills work across sessions is key to building stateful, improving AI workflows.

## Skill Directory Structure

Skills live in `<profile>/skills/<category>/` where `<profile>` is the active Hermes profile (default for most sessions). Each skill directory must contain at minimum a `SKILL.md` file with YAML frontmatter:

```yaml
name: my-skill-name
description: "What this skill does"
version: 1.0.0
author: Your Name
license: MIT
platforms: [windows, linux, macos]
metadata:
  hermes:
    tags: [trigger-word-1, trigger-word-2]
    related_skills: []
```

The `tags` field under `hermes.metadata` contains **trigger keywords** that determine when Hermes automatically routes a user request to this skill. When a user's message matches any tag, Hermes loads the skill and its associated commands.

## Cross-Session Memory

**Persistent memory** survives across Hermes sessions and is stored at the profile level under `<profile>/memories/`. There are two memory targets:

| Target | Purpose | Lifespan |
|---|---|---|
| `user` | Who the user is: name, role, preferences, style conventions | Persistent across all sessions |
| `memory` | Agent notes: environment facts, tool quirks, lessons learned per-task | Persistent, but limited size (purges stale entries when full) |

### Memory Management

- Memory entries are **declarative facts**, not imperative instructions
- When memory reaches its character budget, stale entries are consolidated or replaced
- Use `memory_manage(action='add')` to save facts; use `memory_manage(action='patch')` to update
- Facts stale within a week belong in session history, not persistent memory
- Procedures and workflows belong in **skills** (via `skill_manage`), not bare memory

### How Cross-Session Memory Works

1. **On session start**: Hermes loads the `user` profile (name, preferences, standing conventions) and any relevant `memory` entries
2. **During task execution**: The agent may save lessons learned via `skill_manage` (procedures, pitfalls, user preferences for that task type) or `memory` (facts applicable to any session)
3. **On session end**: Persistent entries remain; task-specific notes may be pruned if they exceed the budget
4. **Next session**: The same profile loads, and the agent can reference prior preferences/patterns without re-discovery

## Skill Routing

When a user message arrives, Hermes:

1. **Checks for direct tool calls** (web_search, terminal, read_file, etc.)
2. **Matches against skill tags**: If the message contains trigger keywords from any skill's `hermes.metadata.tags`, Hermes loads that skill
3. **Executes the skill's behavior**: The skill's markdown body describes when to use it; the agent follows its procedures
4. **Returns results**: The skill's output is delivered to the user; any learned procedures are saved to memory/skills for future sessions

### Adding a New Skill

1. Create `<skill-name>/SKILL.md` with YAML frontmatter including `tags` for routing
2. Optional: add supporting files (references/, templates/, scripts/) relative to the skill dir
3. Register the skill by placing it in the active profile's `skills/` directory
4. Hermes will automatically route messages matching the skill's trigger tags

### Example: repo_auditor Skill

The `python-repo-security-docstring-audit` skill you just created has trigger tags:

```yaml
metadata:
  hermes:
    tags: [repo_auditor, security audit, docstring audit]
```

Now when a user says:
- "audit this repo for missing docstrings"
- "check for hardcoded secrets in my Python project"
- "run the repo security auditor"

Hermes will match these against the `repo_auditor` tag and automatically load `03-hermes-memory/skills/SKILL.md`, executing the audit procedure.

## Best Practices

- **One skill per concern** - separate docstring auditing from secret scanning if they might be used independently
- **Descriptive tags** - use keywords users actually say, not internal code names
- **Keep skills focused** - a skill should do one thing well; complex workflows chain multiple skills
- **Document CLI usage** - always include a `## CLI` section showing how to run the skill manually
- **Version skills** - use `version:` in frontmatter to track updates across sessions