# agnostic-git-mcp

An MCP server in Go that gives Claude Code (or any MCP client) one set of git hosting tools:
pull requests, inline and general comments, reviews, merges, commits, branches, files and code search.
Bitbucket Cloud is supported today. GitHub and GitLab plug in later as new packages under
`internal/provider/`, with no changes to tools or services.

The server calls the Bitbucket REST API 2.0 directly with `net/http`. It uses no host SDK.

## Quick start

```sh
make build                 # bin/agnostic-git-mcp
make test                  # unit + end-to-end tests (fake Bitbucket, no network)
make install               # go install into $(go env GOPATH)/bin
make run                   # stdio server; make run TRANSPORT=http serves http://127.0.0.1:8765/mcp
make help                  # every target
```

Credentials come from the environment only:

```sh
export BITBUCKET_EMAIL=you@example.com
export BITBUCKET_API_TOKEN=...          # Atlassian API token with Bitbucket scopes:
                                        # read:repository:bitbucket, write:repository:bitbucket, read:pullrequest:bitbucket, write:pullrequest:bitbucket
export BITBUCKET_WORKSPACE=acme         # lets tools accept "repo" instead of "acme/repo"
# or: BITBUCKET_AUTH_TYPE=access_token BITBUCKET_ACCESS_TOKEN=...   (workspace/project/repo access token)
```

## Use it in Claude Code

**Just for you.** Run `make claude-add`, or add it by hand:

```sh
claude mcp add --scope user --transport stdio agnostic-git -- "$(go env GOPATH)/bin/agnostic-git-mcp" serve
```

The server reads `BITBUCKET_*` from the environment Claude Code starts in. To pin values for this
server only, add `--env KEY=value` before `--transport`. That stores the value in `~/.claude.json`.

**For a team repository.** Copy `.mcp.json.example` to `.mcp.json` in that repository and commit it.
Tokens stay in each person's shell through `${BITBUCKET_API_TOKEN}`.

**Permissions.** Allow reads without prompts and keep risky writes on ask, in `.claude/settings.json`:

```json
{
  "permissions": {
    "allow": ["mcp__agnostic-git__get_*", "mcp__agnostic-git__list_*", "mcp__agnostic-git__search_code"],
    "ask": ["mcp__agnostic-git__merge_pull_request", "mcp__agnostic-git__close_pull_request",
            "mcp__agnostic-git__create_commit", "mcp__agnostic-git__delete_*"]
  }
}
```

**Check it.** Run `claude mcp get agnostic-git`, or use `/mcp` inside a session.
`agnostic-git-mcp tools` prints the tools your current config registers.

## Safety settings

| Setting | Default | Effect |
|---|---|---|
| `AGM_READ_ONLY` / `app.read_only` | `true` | Only the 18 read tools are registered. |
| `AGM_ALLOW_DESTRUCTIVE` / `app.allow_destructive` | `false` | `merge_pull_request`, `close_pull_request`, `create_commit`, `delete_branch` and `delete_comment` refuse. |
| `AGM_ALLOW_REPOS` / `provider.allow_repos` | `*` | Patterns such as `acme/*` or `acme/api`. Other repos are refused, and search hits from them are dropped. |

These checks run in a guard decorator around the provider, so no tool can bypass them.
See `config.yaml.example` for every option.

## Tools

| Area | Read | Write (destructive marked *) |
|---|---|---|
| Repositories, branches | `list_repositories`, `get_repository`, `list_branches`, `get_branch` | `create_branch`, `delete_branch`* |
| Files, search | `get_file`, `list_directory`, `get_file_history`, `search_code` (content or path) | |
| Commits | `list_commits`, `get_commit`, `get_diff` | `create_commit`* |
| Pull requests | `list_pull_requests`, `get_pull_request`, `get_pull_request_diff`, `get_pull_request_diffstat`, `list_pull_request_commits`, `list_pull_request_activity` | `create_pull_request`, `update_pull_request`, `review_pull_request`, `close_pull_request`*, `merge_pull_request`* |
| Comments | `list_pull_request_comments` | `add_pull_request_comment`, `add_inline_comment`, `reply_to_comment`, `update_comment`, `resolve_comment`, `delete_comment`* |

Bitbucket specifics:
- Pull requests can't be deleted, so `close_pull_request` declines them.
- There is no git push. `create_commit` writes file contents as a new commit through `POST /src`.
- Branches can only be merged through a pull request.
- Long files and diffs come back in slices that fit Claude Code's output limit. Pass `next_offset` back as `offset` to read the next slice.

## Layout

```
cmd/agnostic-git-mcp     cobra CLI: serve, tools, version
internal/app             composition root; app/mcp = server + transports; app/mcp/tool = one handler per tool
internal/service         use cases + guard decorator (read-only, destructive, allowlist)
internal/provider        ProviderItf (the agnostic seam); provider/bitbucket = REST client, models, mappers
internal/entity, dto     neutral models; tool inputs/outputs
internal/mock            mockgen output (make mock)
pkg/                     errorx, logx (stderr), configuration, ptr
```

Coding conventions for contributors and agents are in [AGENTS.md](AGENTS.md).
The design is in `docs/architecture-proposal.html`.
