# AGENTS.md

Guidance for AI coding agents (and humans) working in **agnostic-git-mcp**.

## What this project is

An **MCP (Model Context Protocol) server, written in Go**, that gives an LLM client one
provider-neutral set of tools over git hosting platforms. One tool, such as
`create_pull_request`, works the same way whether the repository lives on Bitbucket,
GitHub or GitLab.

- **Provider 1: Bitbucket Cloud** (REST API 2.0, `https://api.bitbucket.org/2.0`). Build this first.
- **Provider 2: Azure DevOps Services** (REST API 7.1, `https://dev.azure.com`) is in `internal/provider/azuredevops`.
  Repositories are `organization/project/repo`; `RepoRef.Owner` holds `organization/project`.
- Provider 3: GitHub. Provider 4: GitLab. Both come later. Design every interface so they can
  be added **without changing tool or service code**, only by adding a new package
  under `internal/provider/`.

The architecture proposal (layers, interfaces, tool catalogue, Bitbucket endpoint map) is
in the published design artifact. When this file and that design disagree, this file wins
for *style*, and the design wins for *scope*.

---

## Reference codebase: lion-apac

The coding style below comes from our production Go service `lion-apac`
(`bitbucket.org/finaccelteam/lion-apac`). When you are unsure how to write something, copy
how lion-apac does it. Here is what that repo looks like and how its ideas carry over.

### lion-apac layout (observed)

```
cmd/{server,cron,pubsub}/main.go   cobra entrypoints; parse flags → load config → app.New → run
internal/
  app/app.go                       System struct: composition root, wires every dependency
  app/http/                        transport: router.go, middleware/, controller/*_controller.go
  service/service.go               Domain struct: holds every *ServiceItf, builds repos
  service/<feature>/               interface.go (+ *Itf) and impl; region overrides in ph/, vn/
  repository/<backend>/<feature>/  interface.go + impl per data source (db, cache, s3, bigquery, http clients)
  dto/                             request/response structs and mappers (+ *_test.go)
  entity/                          persistence/domain models
  constant/, types/, ctxhelper/    shared internals
  mock/                            mockgen output, never edited by hand
pkg/                               reusable, app-agnostic libs: errorx/v2, logx, configuration,
                                   httpx, ptr, fn, apperror, apiresponse, ...
config.yaml(.example) + .env       YAML config, env vars override it (viper + mergo)
Makefile, lefthook.yml             tooling, pre-commit: go fmt, go vet, golangci-lint, go test
```

### How it maps to this project

| lion-apac concept                         | agnostic-git-mcp equivalent                                  |
|-------------------------------------------|--------------------------------------------------------------|
| `internal/app/http` (echo router)         | `internal/app/mcp` (MCP server, tool registration)            |
| `controller/*_controller.go`              | `internal/app/mcp/tool/*.go`: one handler per MCP tool        |
| `service/*.go` + `service.go` Domain      | `internal/service/*.go`: one file per area, `Domain` in `service.go` |
| `repository/<backend>`                    | `internal/provider/<bitbucket\|github\|gitlab>`               |
| region split (`ph/`, `vn/`) chosen by config | provider chosen by config in `internal/app/app.go` (`newProvider`) |
| `entity/`                                 | `internal/entity/`: neutral PullRequest, Comment, Commit, ... |
| `dto/`                                    | `internal/dto/`: tool input/output schemas                    |
| `decorator_metrics.go`                    | `internal/service/guard.go`: read-only, destructive and allowlist guard around the provider |

---

## Code style rules

### Packages and files
- `cmd/` holds entrypoints only. All logic lives in `internal/`. Code that could be reused outside
  this app goes in `pkg/`.
- Interfaces go in `interface.go`, implementations in `<area>.go`, tests next to them.
  `internal/service` is one package with one file per area (as lion-apac's flat `service/*.go`);
  split an area into its own package only when it grows host- or variant-specific code.
- Package names are short, lowercase and use no underscores (`pullrequest`, not `pull_request`).
  Folder names follow the same rule. lion-apac has a few `snake_case` folders; don't copy those.
- Provider-specific code **never** leaks outside `internal/provider/<name>/`. Services and tools
  import only `internal/provider` (the interfaces) and `internal/entity`.

### Interfaces and constructors
- Interfaces carry the **`Itf` suffix**: `PullRequestServiceItf`, `PullRequestProviderItf`.
- Implementations are exported structs with unexported fields, built by `NewXxx(...)`,
  which **returns the concrete pointer** (`*PullRequestService`). Callers keep the interface.
- Dependencies come in through the constructor. Don't use package-level globals, except for the logger set
  up in `main`.
- Keep interfaces small and split by capability (PR, comment, commit, branch, content).
  A provider implements the ones it supports.
- Use the decorator pattern (embed the interface and override a few methods) for
  cross-cutting concerns, as lion-apac's `leads/decorator_metrics.go` does.

### Methods
- `ctx context.Context` is always the first parameter. Pass it all the way down to `http.NewRequestWithContext`.
- Receiver names are short and consistent per type (`s` for services, `p` for providers, `h`/`t` for tool handlers).
- A method takes an input struct when it has more than 3 parameters (`Create(ctx, repo, entity.NewPullRequest{...})`).
  Services and providers take `entity` types; only the tool layer sees `dto` types.
- Return `(*T, error)` for single objects and `([]*T, *entity.Page, error)` for lists.

### Errors
- Use `pkg/errorx` (a lean version of lion-apac's errorx/v2): `errorx.E(err, errorx.CodeNotFound, errorx.Message("..."), errorx.Fields{...})`.
  `Message` is what the model sees (`errorx.GetMessage`); `Fields` and the wrapped error go to logs only.
  Wrap with context at every layer and never discard an error.
- Map provider HTTP status codes to `errorx.Code` **inside the provider**:
  400/422 → `CodeInvalid`, 401/403 → `CodePermission`, 404 → `CodeNotFound`,
  409 → `CodeConflict`, 429/5xx → `CodeGateway`.
- In the MCP tool layer, turn errors into a tool result with `IsError: true` and a short,
  readable message the model can act on. Never return raw HTTP bodies or tokens.
- When a provider doesn't support an operation, return `provider.ErrNotSupported(hint)`.
  Don't silently do something else instead.

### Logging
- Use `pkg/logx` (zap-based, request-ID aware): `logx.ERR(ctx, err, "pullrequest.merge: failed")`.
  Message format: `<package>.<operation>: <what happened>`.
- **Never log** tokens, Authorization headers or file contents. Mask secrets in config dumps.
- The stdio transport uses stdout for protocol messages. **All logs go to stderr.**

### Comments
- Every exported type and function gets a doc comment that starts with its name.
- Comments explain *why* (as lion-apac's decorator comments do), not what the code already says.

### Configuration
- Put config in `config.yaml` (with a committed `config.yaml.example`). viper reads the file, then
  `applyEnv` overrides it from env vars explicitly. Don't use mergo here: it can't override `true` with `false`.
- Secrets (`BITBUCKET_API_TOKEN`, etc.) come **only** from env, never from committed YAML.

### Testing
- Use `testify/assert` (and `require` for preconditions) with **table-driven tests**
  (`tests := []struct{ name string; ...; want ...; wantErr bool }`) and `t.Run(tt.name, ...)`.
- Mocks: generate them with **`go.uber.org/mock/mockgen`** into `internal/mock/`. lion-apac uses
  the archived `golang/mock`; use the maintained fork here, which has the same API. Don't edit mocks by hand.
- Provider tests use `net/http/httptest` with JSON fixtures in `internal/provider/<name>/testdata/*.json`,
  shaped like real API responses. `internal/app/mcp/tool/tool_test.go` runs the whole stack through an
  in-memory MCP client session. Tests never call a live API, except an opt-in integration
  suite behind the `//go:build integration` build tag.
- Exclude `internal/mock` from coverage:
  `go test $(go list ./... | grep -v /internal/mock) -race -count=1`.

### Formatting and tooling
- Run `make fmt`, `make lint` and `make test` before committing. lefthook runs them on pre-commit
  (`make tools` installs it). golangci-lint runs with its default linters; there is no config file yet.
- Group imports: stdlib first, then everything else (goimports default).
- Keep lines readable. `golines` is available, so don't hand-wrap aggressively.
- Every Makefile target has a `# description` comment, so `make help` lists it.

---

## MCP-specific rules

- Tool names are `snake_case` verbs (`get_pull_request`, `add_inline_comment`) and provider-neutral.
  Never name a tool `bitbucket_*`.
- Every tool input has a JSON schema with descriptions on every field. The model reads them.
- Set MCP tool annotations correctly: `readOnlyHint` for reads, `destructiveHint` for merge,
  decline, delete and commit.
- Respect the **read-only mode** and **repo allowlist** from config. `service.New` wraps the provider in
  `Guard`, so a tool can never skip them. In read-only mode write tools aren't registered either.
- Register tools with `add(r, name, title, description, kindRead|kindWrite|kindDestructive, fn)` in
  `internal/app/mcp/tool`. The kind sets the annotations and read-only hiding.
- Paginate. Inputs embed `dto.Page` (`page_size`, `cursor`), and outputs return `dto.ListOutput` with `next_cursor`.
- Long text (files, diffs) goes through `Handler.slice`, which returns `truncated` and `next_offset`.

## Calling the git host APIs
- **No host SDKs or Go modules** (no Bitbucket, go-github or go-gitlab clients). Each provider
  calls the REST API directly with `net/http`. It keeps its own unexported JSON structs in `model.go` and maps
  them to `internal/entity` in `mapper.go`.
- One `client.go` per provider owns the base URL, auth header, retries with backoff on 429/5xx
  (honour `Retry-After`), pagination and redirects. Bitbucket's PR diff answers with a 302 to `/diff/{spec}`.
- The module path is `agnostic-git-mcp` (not under `bitbucket.org`). Change it in `go.mod`, in the imports and in the Makefile's `MODULE` once a hosting path is chosen.

## Claude Code integration rules
- The server is registered as `agnostic-git`, so tools appear as `mcp__agnostic-git__<tool>`. Keep tool
  names stable, because users write permission rules against them (`mcp__agnostic-git__get_*`).
- Claude Code's default output limit is 25,000 tokens (`MAX_MCP_OUTPUT_TOKENS`), and text over
  50,000 characters is saved to a file instead of shown inline. Cap every tool result at `limits.max_result_chars`
  (default 40,000) and return `truncated: true` and a cursor.
- Errors over about 11,000 characters are cut to head and tail, so keep error text short.
- Don't make network calls during MCP initialize, because startup is bound by `MCP_TIMEOUT`.
- Keep `.mcp.json.example` and the README setup section in sync with the CLI flags and env var names.

## Common commands

```
make help          # list targets
make build         # bin/agnostic-git-mcp with version ldflags
make run           # build, then serve (TRANSPORT=stdio|http, CONFIG=config.yaml if present)
make install       # go install into GOBIN / GOPATH/bin
make claude-add    # install + register with Claude Code as "agnostic-git" (SCOPE=local|user)
make test          # tests with -race, excluding internal/mock
make lint          # go vet + golangci-lint
make mock          # regenerate internal/mock (mockgen via go run, pinned)
make tools         # install golangci-lint v2 and lefthook, set up the pre-commit hook
```

## Don'ts
- Don't add a provider-specific field to `internal/entity`. Put it in a `Raw`/`Extra` map if you must.
- Don't shell out to `git`, except in a future, explicitly scoped local-git provider.
- Don't commit `.env`, real tokens or recorded fixtures that contain private repository data.
