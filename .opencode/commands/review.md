---
description: Review the current uncommitted changes (or a given commit range / paths) and return ranked findings
agent: reviewer
subtask: true
---

Review the current uncommitted working tree (`git status`, `git diff`, untracked
files), unless a scope is given here: $ARGUMENTS

Use your checklist and report format. Be concrete: file:line, problem, why it
matters, suggested fix.
