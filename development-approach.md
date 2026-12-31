# Development approach

How we build Kitchen Hub. *What* we build is in
[the PRD](planning/kitchen-hub-final-prd-implementation-spec.md).

## Pull requests

- Every change reaches `main` through a PR. **Nothing is merged without the owner's explicit approval.**
- Only PRs the owner approved are merged: approval of one PR is not approval of the ones above it.
  An approval is an official one, or a comment from the owner with 👍 and nothing else. Before merging, all threads must be
  resolved and all checks green.
- Titles follow `[STAGE N] -n- <name>`, where `n` is the position inside the stage. Example: `[STAGE 0] -2- Go backend foundation`.
- PRs are **stacked**: each branch starts from the previous one, and each PR targets the previous branch.
- The stack is updated with **rebase, never merge commits**.
- Split by meaning. Prefer one complete, bigger feature (API + UI + tests) over many fragments.
- Size: aim for under 2k changed lines, 3k at most, unless splitting would make no sense.
  Lockfiles, generated files and `planning/` do not count.
- Each PR leaves the app working, with `make check` and `make e2e` green (from the PR that introduces each target).
- The PR description says what changed, how it was verified, and what was left out.

### Working with the stack

```bash
# Start the next PR from the tip of the stack
git switch -c stage0/05-next stage0/04-current
gh pr create --base stage0/04-current

# Change an earlier PR, then move everything above it
git switch stage0/02-foo                       # edit and commit
git switch stage0/05-next                      # tip of the stack
git rebase --update-refs stage0/02-foo         # moves every branch in between
git push --force-with-lease origin <each moved branch>

# After PR 02 is approved and rebase-merged into main
gh pr edit <PR 03> --base main                 # retarget BEFORE deleting branch 02
git fetch origin
git switch stage0/05-next
git rebase --update-refs --onto origin/main stage0/02-foo
git push --force-with-lease origin <each moved branch>
```

Merge from the bottom up with GitHub's "Rebase and merge". Rebase merging rewrites commit ids,
which is why the rest of the stack needs `--onto`.

### Review comments

When the owner asks to check the comments:

1. Read all of them with `gh`: review threads (`gh api repos/{owner}/{repo}/pulls/<n>/comments`), reviews
   (`.../pulls/<n>/reviews`) and the conversation (`.../issues/<n>/comments`).
2. Assess each one critically. A comment can be wrong or outdated; say so with the reason instead of changing good code.
3. Fix what is necessary in the PR the comment belongs to, then rebase the stack above it.
4. Reply to every comment with what changed (and the commit) or why nothing did.
5. **Never resolve the threads.** That is the owner's decision.

## Backend architecture

Requests go one way: **handler → service → repo**.

| Layer | Package | Does | Must not |
| :--- | :--- | :--- | :--- |
| Handler | `internal/handler` | Endpoints: input and output types, validation, status codes | Contain business rules or SQL |
| Service | `internal/service` | Business logic, transactions across repos, publishing events | Know about HTTP or SQL |
| Repo | `internal/repo` | All SQL, migrations, mapping rows to types | Make business decisions |

- Dependencies are passed in through constructors and wired in `internal/app`. Shared types and errors live in `internal/domain`.
- The Telegram bot and background jobs are entry points like handlers: they call services, never repos.
- Third-party APIs (Gemini, weather, Telegram) get their own client packages, used by services.

### API documentation

Every endpoint is registered through [Huma](https://huma.rocks), which builds the OpenAPI spec from the Go
types that handle the request, so the documentation matches the code.

- Swagger UI: `/api/docs`. Raw spec: `/api/openapi.json`.
- `docs/openapi.yaml` is the committed copy. `make openapi` regenerates it, and a test fails when it is stale.
- The same command regenerates the TypeScript types in `web/src/api/schema.d.ts`; `make lint` fails when they are stale.
- Each operation needs a summary, a tag and its possible error codes.

## Testing

| Kind | Tool | Use it for |
| :--- | :--- | :--- |
| **Integration (default)** | `go test` | Real HTTP handlers and a real temporary SQLite file. Only third-party services are faked, with `httptest` servers. |
| **UI** | Playwright, one Chrome project | User flows against the real Go binary and a temporary database, at iPad size (1024x768). |
| **Unit (only where it pays)** | `go test`, Vitest | Pure logic with many edge cases: timer arithmetic, formatting, parsing. |

- Go integration tests live in `internal/app` and run the whole wired app with a controllable clock.
- Do not mock our own database or packages, and do not write unit tests that repeat an integration test.
- Tests never call Gemini, Telegram, Open-Meteo or Unsplash.
- A bug fix comes with a test that fails without it.

## Quality gates

- Go: `golangci-lint` (also checks formatting), `go test -race`.
- TypeScript: `tsc --noEmit` in strict mode, ESLint, Vitest.
- GitHub Actions runs lint, type checks, tests, build and Playwright on every PR, including stacked ones.

## Commands

The `Makefile` is the only entry point; CI calls the same targets. Run `make help` for the list.

| Target | Purpose |
| :--- | :--- |
| `make setup` | Install dependencies and pinned tools |
| `make dev` / `make dev-web` | Run the server / the web app with hot reload |
| `make run` | Build everything and run the real binary |
| `make build` | Build the web bundle and the Go binary |
| `make lint` / `make test` / `make e2e` | Linters and type checks / Go and Vitest / Playwright |
| `make check` | Lint and test: run before every push |
| `make exam` | Measure the assistant with the real Gemini: before and after every change to its prompts, actions or models. `docs/exam-history.md` has a line for each complete one |

Targets are added by the PR that introduces the code they run.

## Secrets and personal data

The repository is **public**.

- Secrets live only in the git-ignored `.env`; `.env.example` lists variable names with empty values.
- `data/` (database, photos, memories, backups) is never committed.
- `make secrets` (part of `make check`) scans tracked and staged files for keys. A leaked key must be revoked; deleting the commit is not enough.
- **Tell the owner at once about any secret that may be compromised**, even when unsure: what, where, since when, and
  whether it left this machine. Do not fix it quietly.

## Roadmap as PRs

Branches are named `stageN/0n-topic`.
Not built: the native mobile app from Stage 5.

| Stage | PRs |
| :--- | :--- |
| 0 | 1 docs, 2 backend foundation, 3 web shell, 4 Home, 5 cooking, 6 Gemini, 7 Telegram |
| 1 | 1 fridge and shopping list, 2 product scanner, 3 Telegram shopping sync |
| 2 | 1 macros diary, 2 finish and log a meal, "what can we cook" filters |
| 3 | 1 media tab, 2 Spotify, 3 daily memories |
| 4 | 1 background service, Raspberry Pi and Google Calendar, 2 daily backup on the Mac |
| 5 | 1 photo memories, 2 aisle navigator, 3 voice control |
| 6 | 1 confidence and editable diary, 2 groceries from photos, 3 assistant, 4 recipes from videos in the background, 5 Instagram memories, 6 language and local goods, 7 planning and shopping by recipe, 8 one entry per product |
| 7 | 1 journal, 2 pieces and packages, 3 label first, 4 complete meals, 5 exam, 6 assistant with a few actions |
