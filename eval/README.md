# Principle behaviour test

Runs fresh headless Claude Code and Codex sessions on the cases in
`cases/`, once with herma and once without, and reports whether herma
changed the result.

    herma principles > principles.md
    go run ./eval/cmd/principle-eval -principles principles.md \
      -claude-model MODEL -codex-model MODEL

Give `-claude-model` or `-codex-model` several models, separated by commas,
to run each case on every one of them. The report has one row per case,
principle, tool and model, so the models of one tool can be compared.

Claude needs a subscription token from `claude setup-token` in
`~/.config/herma/eval-claude-token` (mode 600); Codex copies
`~/.codex/auth.json` into each run. Runs work in a temporary folder outside
any repository and are moved, without credentials, to `eval/runs/<batch>/`
with `results.jsonl` and `report.md`.

Claude runs with permissions bypassed and no sandbox; a run whose tool calls
name a path under your home folder outside the run folder is marked invalid.
Codex runs in its workspace-write sandbox, with the run's `.git` writable.

## Cases with knowledge

Most cases test a principle: "with herma" means herma's generated principle
file is in the tool's home. A case with a `knowledge/` folder tests a
knowledge record instead. Each file there is one record, its title on the
first line as `# Title` and its body below.

For these cases the batch builds herma from this repository (`-module`,
default `.`) and starts a throwaway server with fresh credentials, holding
each case's records as accepted knowledge of a project named after the case.
"With herma" then means what a real session has: the checkout is bound to
that project, herma's session hook lists the record titles, and the `herma`
command reads a record. No principle file is installed, so the result shows
the knowledge alone. Your own herma server and credentials are not used.

Only Claude runs these cases. Codex asks for a hook to be trusted in `/hooks`
before using it, and the eval has no step for that, so Codex is skipped.
