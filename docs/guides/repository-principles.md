# Give a repository its own principles

Sessions in this repository get its own principles on top of your global
ones, and start with an index of the repository's open tasks and knowledge.

A repository connected to a herma *project* this way is a *bound repository*.
Its `.herma-project.json` file names the project.

You need herma set up on this machine; see
[set up herma on one machine](set-up-one-machine.md).

## 1. Bind the repository

From the repository root:

```sh
herma project bind
```

```json
{
  "max_bytes": 10000,
  "path": "/Users/YOU/code/my-repository/.herma-project.json",
  "project": "created",
  "project_id": "rec_5f64be531d0ee3d00ddfc54ab6b5629c",
  "project_title": "my-repository"
}
```

herma names the project after the folder. If a project with that name already
exists, as when you bind a second clone, it uses that one and says `"found"`.
Pass `--title NAME` for another name, or `--project PROJECT_ID` for a project
you already have.

## 2. Commit the binding

```sh
git add .herma-project.json
git commit -m 'chore: bind the repository to herma'
```

It holds only the project ID and a size budget, no address or token. Committed,
it binds every clone and worktree.

## 3. Add the repository's principles

Agents working here propose principles for this project when a rule applies
only here. You can propose one yourself, with the `project_id` from step 1:

```sh
herma create --kind principle --project PROJECT_ID \
  --title 'Keep migrations reversible' \
  --body 'Every migration here ships with its down step.' --sources 'team decision'
```

Then accept it as in [review what agents propose](review-proposals.md).

## Check that it worked

```sh
herma status
```

The output shows `"bound": true` and your `"project_id"`. List the
repository's principles:

```sh
herma principles --project PROJECT_ID
```

Start a new session in the repository. Claude Code finds the principles in
`.claude/rules/herma/principles.md`; Codex gets them in its session context.
herma writes that file and keeps it out of git; don't edit it.

## Stop using herma in a repository

Delete `.herma-project.json` and `.claude/rules/herma/`.

## If something goes wrong

- **`"bound": false`.** Run the command inside the repository, and check that
  `.herma-project.json` is there.
- **`project bind` says several projects have that title.** Pick one of the
  IDs it lists and pass it with `--project`.
- **Sessions say "check this repository's .herma-project.json binding".**
  herma could not read the file. Delete it and run `project bind` again.
- **`project bind` refuses to change an existing binding.** Edit
  `.herma-project.json` yourself to change its project.
- **A principle you added applies everywhere.** It was created without
  `--project`. Ask an agent to propose it again with `--project`, accept it,
  and reject the global one.

Worktrees, nested folders and bindings in your home folder are covered in
[session hooks](../reference/sessions.md#installing-the-hook).
