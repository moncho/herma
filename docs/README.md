# herma documentation

## Guides

Each guide gets one job done.

- [Set up herma on one machine](guides/set-up-one-machine.md)
- [Add another machine](guides/add-another-machine.md)
- [Review what agents propose](guides/review-proposals.md)
- [Give a repository its own principles](guides/repository-principles.md)
- [Back up and restore](guides/back-up-and-restore.md)
- [Upgrade](guides/upgrade.md)
- [Coordinate work between agent sessions](guides/coordinate-agent-sessions.md), for agents

## Reference

Every flag, file, limit and edge case.

- [The command line](reference/cli.md): commands, flags, output, conflicts and retries, search and filters
- [Records, roles and review](reference/records.md): record kinds, roles, review rules, custom kinds
- [Session hooks and context](reference/sessions.md): the hook, bindings, worktrees, principle files, context formats
- [The Claude Code plugin](reference/claude-plugin.md): status line, tools, settings, removal, `herma status`
- [The server](reference/server.md): installing, data folder, identities, remote clients, errors, export, backups
- [Recall, usage, changes and MCP](reference/api.md)

## Design

[Design notes](design.md): how herma is built and its current limits.

herma is a new, independent project inspired by the
[external knowledge base described in The Ground Truth](https://thegroundtruth.media/i/217789967/external-knowledge-base).
Real tasks stay in your issue tracker; herma links to them rather than
duplicating them.
