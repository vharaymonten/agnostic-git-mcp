# AGENTS.md

Guidance for AI coding agents and humans working in **agnostic-git-mcp**.

## What this project is

An MCP (Model Context Protocol) server in Go that gives an LLM client one provider-neutral
set of tools over git hosting platforms. A tool such as `create_pull_request` works the same
way whichever host the repository lives on.

| Provider | Status | Package | Repository format |
|---|---|---|---|
| Bitbucket Cloud (REST 2.0) | done | `internal/provider/bitbucket` | `workspace/repo` |
| Azure DevOps Services (REST 7.1) | done | `internal/provider/azuredevops` | `organization/project/repo` (`RepoRef.Owner` is `organization/project`) |
| GitHub, GitLab | planned | | |

Adding a host means a new package under `internal/provider/`, its settings in
`pkg/configuration`, and its case in `internal/app/app.go`. It must **not** need tool or service changes.

The original design is in `docs/architecture-proposal.html`. Where it disagrees with this file,
this file wins for *style* and the design wins for *scope*.

## Layout

```
cmd/agnostic-git-mcp/       cobra entrypoint: flags, load config, app.New, run
internal/
  app/app.go                composition root: wires every dependency, picks the provider
  app/mcp/                  MCP server and transports (stdio, HTTP)
  app/mcp/tool/             one handler per MCP tool, one file per area; names.go
  service/                  rules and validation; Domain in service.go, policy in guard.go
  provider/                 the interfaces every git host implements
  provider/<name>/          one package per host: client, model, mapper, constant
  entity/                   provider-neutral models and enums
  dto/                      tool input and output schemas
  constant/                 build info and shared protocol constants
  mock/                     mockgen output, never edited by hand
pkg/                        reusable, app-agnostic: configuration, errorx, logx, oauthx, ptr, unidiff
```

Calls go tool → service → guard → provider. Tools see `dto` and `entity`; services and
providers take `entity` only.

The style comes from the production service `lion-apac`. When this file does not cover
something, follow the existing code here, then lion-apac if you have access to it.

## Code style

### Packages and files
- `cmd/` holds entrypoints only. Logic lives in `internal/`; code reusable outside this app goes in `pkg/`.
- Interfaces go in `interface.go`, implementations in `<area>.go`, tests next to them.
- `internal/service` is one package with one file per area. Split an area out only when it
  grows host- or variant-specific code.
- Package and folder names are short, lowercase and without underscores (`pullrequest`).
- Provider-specific code **never** leaks outside `internal/provider/<name>/`. Services and tools
  import only `internal/provider` (the interfaces) and `internal/entity`.

### Constants and enums
- Declare enum and constant values as named constants, not inline literals.
- Host-specific values go in `internal/provider/<name>/constant.go`, neutral enums in
  `internal/entity`, shared HTTP values in `internal/constant`, env var names in
  `pkg/configuration/env.go`, and tool names in `internal/app/mcp/tool/names.go`.
- JSON keys, URL path segments, query parameter names and message text may stay inline.

### Interfaces and constructors
- Interfaces carry the **`Itf` suffix**: `PullRequestServiceItf`, `PullRequestProviderItf`.
- Implementations are exported structs with unexported fields, built by `NewXxx(...)`, which
  **returns the concrete pointer**. Callers keep the interface.
- Dependencies come in through the constructor. No package-level globals, except the logger set up in `main`.
- Keep interfaces small and split by capability (PR, comment, commit, branch, content).
- Use the decorator pattern (embed the interface, override methods) for cross-cutting
  concerns, as `service/guard.go` does.

### Methods
- `ctx context.Context` is always the first parameter, passed down to `http.NewRequestWithContext`.
- Receiver names are short and consistent per type (`s` for services, `p` for providers, `h` for tool handlers).
- Take an input struct when there are more than 3 parameters (`Create(ctx, repo, entity.NewPullRequest{...})`).
- Return `(*T, error)` for single objects and `([]*T, *entity.Page, error)` for lists.

### Errors
- Use `pkg/errorx`: `errorx.E(err, errorx.CodeNotFound, errorx.Message("..."), errorx.Fields{...})`.
  `Message` is what the model sees; `Fields` and the wrapped error go to logs only.
- Wrap with context at every layer and never discard an error.
- Map HTTP statuses to codes **inside the provider**, with `provider.CodeFromStatus`:
  400/422 → `CodeInvalid`, 401/403 → `CodePermission`, 404 → `CodeNotFound`,
  409 → `CodeConflict`, 429/5xx → `CodeGateway`.
- The tool layer returns errors as a result with `IsError: true` and a short message the model
  can act on. Never return raw HTTP bodies or tokens.
- For an operation a host lacks, return `provider.ErrNotSupported(hint)`. Don't silently do something else.

### Logging
- Use `pkg/logx`: `logx.ERR(ctx, err, "pullrequest.merge: failed")`, with messages as
  `<package>.<operation>: <what happened>`.
- **All logs go to stderr.** The stdio transport uses stdout for protocol messages.
- **Never log** tokens, Authorization headers or file contents. Mask secrets in config dumps.

### Comments
- Every exported type and function gets a doc comment that starts with its name.
- Comments explain *why*, not what the code already says.

### Configuration
- Settings live in `config.yaml` (with a committed `config.yaml.example`). viper reads the file,
  then `applyEnv` applies env vars explicitly. Don't use mergo: it can't override `true` with `false`.
- Secrets (`BITBUCKET_API_TOKEN`, etc.) come **only** from the environment or `.env`, never from YAML.
  The one exception is the refresh token saved by `login`: it lives in the system keychain
  (`oauthx.KeyringStore`), never in a file.

### Testing
- Write **table-driven tests** with `testify/assert` (`require` for preconditions) and `t.Run(tt.name, ...)`.
- Generate mocks with `make mock` (`go.uber.org/mock/mockgen`).
- Provider tests use `httptest` with JSON fixtures in `internal/provider/<name>/testdata/`, shaped
  like real API responses. `internal/app/mcp/tool/tool_test.go` runs the whole stack through an
  in-memory MCP client session.
- Tests never call a live API, except the opt-in suite behind the `//go:build integration` tag.

### Formatting
- Run `make fmt`, `make lint` and `make test` before committing. `make tools` installs the
  linter and a lefthook pre-commit hook that runs the same checks.
- Group imports: stdlib first, then everything else.
- Keep lines readable, but don't hand-wrap aggressively.

## MCP tools

- Tool names are `snake_case` verbs (`get_pull_request`) and provider-neutral, never `bitbucket_*`.
  Keep them stable: users write permission rules against them (`mcp__agnostic-git__get_*`).
- Register tools with `add(r, name, title, description, kind, fn)`. The kind sets the MCP
  annotations and whether read-only mode hides the tool:
  - `kindRead`: reads.
  - `kindWrite`: non-destructive changes.
  - `kindComment`: comment writes, which `allow_comments` keeps on in read-only mode.
  - `kindDestructive`: merge, close, delete and commit; these also need `allow_destructive`.
- Every input field has a `jsonschema` description. The model reads them.
- `service.New` wraps the provider in `Guard`, so no tool can skip the read-only, destructive
  or repo allowlist checks.
- Paginate: inputs embed `dto.Page`, and outputs return `dto.ListOutput` with `next_cursor`.
- Long text (files, diffs) goes through `Handler.slice`, which returns `truncated` and `next_offset`.

### Claude Code limits
- Output is limited to 25,000 tokens by default (`MAX_MCP_OUTPUT_TOKENS`), and text over 50,000
  characters is saved to a file. Cap every result at `limits.max_result_chars` (default 40,000).
- Errors over about 11,000 characters are cut to head and tail, so keep error text short.
- Don't make network calls during MCP initialize: startup is bound by `MCP_TIMEOUT`.
- Keep `.mcp.json.example` and the README setup section in sync with the CLI flags and env var names.

## Calling the git host APIs

- **No host SDKs.** Each provider calls the REST API with `net/http`, keeps unexported JSON
  structs in `model.go` and maps them to `internal/entity` in `mapper.go`.
- One `client.go` per provider owns the base URL, auth, pagination, redirects, and retries with
  backoff on 429/5xx (honouring `Retry-After`).

## Commands

Run `make help` for the full list.

```
make build         # build bin/agnostic-git-mcp
make run           # build, then serve (TRANSPORT=stdio|http, CONFIG=config.yaml if present)
make claude-add    # install and register with Claude Code as "agnostic-git" (SCOPE=local|user)
make fmt           # format code
make lint          # go vet and golangci-lint
make test          # unit tests with -race, excluding internal/mock
make mock          # regenerate internal/mock
make tools         # install golangci-lint and lefthook, set up the pre-commit hook
```

Give every new Makefile target a `# description` comment so `make help` lists it. The module path is
`github.com/vharaymonten/agnostic-git-mcp`; to change it, update `go.mod`, the imports and the Makefile's `MODULE`.

## Don'ts

- Don't add a provider-specific field to `internal/entity`. Put it in a `Raw`/`Extra` map if you must.
- Don't shell out to `git`, except in a future, explicitly scoped local-git provider.
- Don't commit `.env`, real tokens, or fixtures that contain private repository data.
