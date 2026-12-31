# agnostic-git-mcp

An MCP server in Go that gives Claude Code (or any MCP client) one set of git hosting tools:
pull requests, inline and general comments, reviews, merges, commits, branches, files and code search.
Bitbucket Cloud and Azure DevOps Services are supported today. GitHub and GitLab plug in later as
new packages under `internal/provider/`, with no changes to tools or services.

The server calls the Bitbucket REST API 2.0 and the Azure DevOps REST API 7.1 directly with
`net/http`. It uses no host SDK. One server talks to one provider, chosen by `AGM_PROVIDER`
(`bitbucket` by default, or `azuredevops`).

## Quick start

```sh
make build                 # bin/agnostic-git-mcp
make test                  # unit + end-to-end tests (fake hosts, no network)
make install               # go install into $(go env GOPATH)/bin
make run                   # stdio server; make run TRANSPORT=http serves http://127.0.0.1:8765/mcp
make help                  # every target
```

Credentials come from the environment, or from a `.env` file (copy `.env.example`):

```sh
export BITBUCKET_EMAIL=you@example.com
export BITBUCKET_API_TOKEN=...          # Atlassian API token, scopes listed under "Token access" below
export BITBUCKET_WORKSPACE=acme         # lets tools accept "repo" instead of "acme/repo"
# or: BITBUCKET_AUTH_TYPE=access_token BITBUCKET_ACCESS_TOKEN=...   (workspace/project/repo access token)
# or: BITBUCKET_AUTH_TYPE=oauth, then sign in as shown under "Sign in with a browser"
```

## Azure DevOps

Set `AGM_PROVIDER=azuredevops`. Repositories are `organization/project/repo`, for example
`contoso/web/api`; a repository name with spaces is written as it is.

```sh
export AGM_PROVIDER=azuredevops
export AZURE_DEVOPS_ORGANIZATIONS=contoso,fabrikam   # first one is the default owner
export AZURE_DEVOPS_PROJECT=web         # optional: lets tools accept "repo" alone
export ENTRA_TENANT_ID=... ENTRA_APPLICATION_ID=... ENTRA_CLIENT_SECRET=...
# or: AZURE_DEVOPS_AUTH_TYPE=pat AZURE_DEVOPS_PAT=...
# or: AZURE_DEVOPS_AUTH_TYPE=oauth, then sign in as shown under "Sign in with a browser"
```

**Service principal (the default).** The server gets tokens from Microsoft Entra ID with the
client credentials flow and renews them before they expire. Register an app in the Entra admin
center and create a client secret. Then, in each Azure DevOps organization, add the app under
**Organization settings > Users** with **Basic** access (Stakeholder can't read code), and add it
to the projects it should see: **Readers** for read-only use, **Contributors** for writes. Until
it's added, every call fails with "the identity is not a user of organization ...".

**Personal access token.** Set `AZURE_DEVOPS_AUTH_TYPE=pat` and `AZURE_DEVOPS_PAT`. Scopes:
**Code: Read** for read tools, **Code: Read & write** for write tools.

`AZURE_DEVOPS_ORGANIZATIONS` limits the organizations the server will call. Leave it empty to
allow any organization the credentials can open. To limit repositories within them, use
`AGM_ALLOW_REPOS` with three-part patterns such as `contoso/*/*` or
`contoso/web/*`. A `*` never matches across a `/`.

Azure DevOps specifics:
- `close_pull_request` abandons the pull request. A message is posted as a comment first.
- `merge_pull_request` completes the pull request: `merge_commit` is a no-fast-forward merge,
  `squash` is squash, and `fast_forward` is rebase and fast-forward. Completion runs in the
  background, so the tool polls until it finishes or returns `pending`. Branch policies apply.
- `review_pull_request` votes as the signed-in identity (the service principal or you): approve (10), request changes
  (waiting for author, -5), or reset (0).
- Reviewers can be given as user ids (GUIDs) or email addresses.
- Comment ids combine the thread and the comment: comment 3 of thread 138 is `1380003`.
- Diffs are built by the server from the two versions of each changed file, because the API
  has no patch endpoint. They apply with `git apply`. Files over 1 MB are listed without content,
  and new or deleted files are shown with mode 100644.
- `search_code` needs the Code Search extension in the organization. While Code Search is still
  indexing, the tool says so; `mode: path` works without it.
- `list_commits` without a revision lists the default branch, not every branch.

Repositories can also be named `project/repo`, which uses the first organization in
`AZURE_DEVOPS_ORGANIZATIONS`, or just `repo` when `AZURE_DEVOPS_PROJECT` is set.

To check real organizations, run the read-only integration tests. The first calls every read tool
through MCP; the second calls the provider directly on one repository and pull request:

```sh
AGM_ENV_FILE=$PWD/.env AZDO_IT_ORGS=org1,org2 \
  go test -tags integration -run Integration -v ./internal/app/mcp/tool/
AGM_ENV_FILE=$PWD/.env AZDO_IT_REPO=org/project/repo AZDO_IT_PR=42 \
  go test -tags integration -run Integration -v ./internal/provider/azuredevops/
```

## Sign in with a browser

With auth type `oauth` you sign in once in the browser, and the server acts as you and renews
its access by itself. Each host has its own sign-in: a Microsoft one does not work on Bitbucket.

```sh
agnostic-git-mcp login azuredevops   # or: login bitbucket
agnostic-git-mcp logout azuredevops  # removes the sign-in from this computer
```

The sign-in is a refresh token kept in the system keychain (macOS Keychain, Windows Credential
Manager or Linux Secret Service). Other programs running as you may be able to read it. `logout`
deletes it here but does not revoke it at the host. After signing in as someone else, restart the
server. This auth type works with the stdio transport only, because over HTTP every caller would
act as you.

**Azure DevOps.** Set `AZURE_DEVOPS_AUTH_TYPE=oauth`, `ENTRA_TENANT_ID` and
`ENTRA_APPLICATION_ID`; no client secret is used. In the Entra admin center, on the app registration:

1. **Authentication**: add the **Mobile and desktop applications** platform with the redirect URI
   `http://localhost`, and turn on **Allow public client flows**.
2. **API permissions**: add **Azure DevOps** delegated permissions for code: `vso.code` for read
   tools, `vso.code_write` for write tools. Grant admin consent if your tenant requires it.

You need a work or school account; personal Microsoft accounts are not supported.

**Bitbucket.** Create a consumer under **Workspace settings > OAuth consumers** with the callback
URL `http://localhost:8766/callback` and the permissions listed under "Access token" below. Then set
`BITBUCKET_AUTH_TYPE=oauth`, `BITBUCKET_OAUTH_CLIENT_ID` (the key) and
`BITBUCKET_OAUTH_CLIENT_SECRET` (the secret). Bitbucket needs the secret on every renewal, so keep it set.

## Token access

You can authenticate with an **Atlassian API token** (the default), a Bitbucket **access token**, or
a browser sign-in (above).
Bitbucket app passwords are not supported because Atlassian has switched them off.

### Atlassian API token (`BITBUCKET_AUTH_TYPE=api_token`, the default)

Create one at **id.atlassian.com > Account settings > Security > Create and manage API tokens >
Create API token with scopes**. Choose **Bitbucket** as the app, then select these scopes:

| Scope | Needed for | Tools |
|---|---|---|
| `read:repository:bitbucket` | Always, even in read-only mode | `list_repositories`, `get_repository`, `list_branches`, `get_branch`, `get_file`, `list_directory`, `get_file_history`, `search_code`, `list_commits`, `get_commit`, `get_diff` |
| `read:pullrequest:bitbucket` | Always, even in read-only mode | `list_pull_requests`, `get_pull_request`, `get_pull_request_diff`, `get_pull_request_diffstat`, `list_pull_request_commits`, `list_pull_request_activity`, `list_pull_request_comments` |
| `write:repository:bitbucket` | Only when `AGM_READ_ONLY=false` | `create_branch`, `delete_branch`*, `create_commit`* |
| `write:pullrequest:bitbucket` | When `AGM_READ_ONLY=false`, or `AGM_ALLOW_COMMENTS=true` for the comment tools only | `create_pull_request`, `update_pull_request`, `review_pull_request`, `close_pull_request`*, `merge_pull_request`*, `add_pull_request_comment`, `add_inline_comment`, `reply_to_comment`, `update_comment`, `resolve_comment`, `delete_comment`* |

\* Destructive tools also need `AGM_ALLOW_DESTRUCTIVE=true`.

For read-only use, the two `read:` scopes are enough. Grant the `write:` scopes only if you turn
read-only mode off.

Set `BITBUCKET_EMAIL` to the email address of the Atlassian account that owns the token. It is
not your Bitbucket username. The token can only reach repositories that this account can open.

### Access token (`BITBUCKET_AUTH_TYPE=access_token`)

Use this for a bot or shared setup. Create it in Bitbucket under **Repository settings**,
**Project settings** or **Workspace settings > Access tokens**, and set it as
`BITBUCKET_ACCESS_TOKEN`. `BITBUCKET_EMAIL` is not needed. Select these permissions:

| Permission | Needed for |
|---|---|
| Repositories: Read | Every read tool on repositories, branches, files, commits and search |
| Pull requests: Read | Every read tool on pull requests and comments |
| Repositories: Write | `create_branch`, `delete_branch`, `create_commit` |
| Pull requests: Write | Every pull request and comment write tool, including merge |

A repository access token only works for its own repository. `list_repositories` and `search_code`
cover the whole workspace, so they need a workspace access token.

### Other requirements

- **`search_code`** needs code search to be available for the workspace in Bitbucket. Without it,
  the tool returns an error and every other tool still works.
- **`merge_pull_request`** follows the repository's branch restrictions and merge checks. A token
  with every scope still can't merge a pull request that Bitbucket would block in the web UI.
- **If a tool fails with "Bitbucket denied access"**, the token is missing a scope from the tables
  above, or the account can't open that repository.

## Use it in Claude Code

**Just for you.** Run `make claude-add`, or add it by hand:

```sh
claude mcp add --scope user --transport stdio agnostic-git -- "$(go env GOPATH)/bin/agnostic-git-mcp" serve
```

The server reads `BITBUCKET_*` from the environment Claude Code starts in. To pin values for this
server only, add `--env KEY=value` before `--transport`. That stores the value in `~/.claude.json`.

**Using a `.env` file.** At startup the server loads the first file it finds among `--env-file`,
`$AGM_ENV_FILE`, `./.env` (the project folder Claude Code starts it in) and
`~/.config/agnostic-git-mcp/.env`. A variable set to a non-empty value in the real environment
takes precedence over the file. Keep `.env` out of git.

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
| `AGM_ALLOW_COMMENTS` / `app.allow_comments` | `false` | With `read_only` on, also registers `add_pull_request_comment`, `add_inline_comment`, `reply_to_comment`, `update_comment` and `resolve_comment` (23 tools). Every other write tool stays hidden, and `delete_comment` still needs `read_only` off and `allow_destructive`. |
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
internal/provider        ProviderItf (the agnostic seam); provider/bitbucket, provider/azuredevops = REST client, models, mappers
internal/entity, dto     neutral models; tool inputs/outputs
internal/mock            mockgen output (make mock)
pkg/                     errorx, logx (stderr), configuration, ptr, unidiff (unified diffs for hosts without a patch API)
```

Coding conventions for contributors and agents are in [AGENTS.md](AGENTS.md).
The design is in `docs/architecture-proposal.html`.
