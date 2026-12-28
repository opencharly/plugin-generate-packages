# AGENTS.md — plugin-generate-packages

Standalone plugin repo owning the `charly release-package` command
(`subcommand:release_package`). The plugin is the Go module
`github.com/opencharly/plugin-generate-packages` at the repository root, and the root
`charly.yml` is its plugin candy: `module:`, `provide:`, `need:` and the `step:` check.

Canonical files:

- `charly.yml` — the `plugin-generate-packages:` plugin candy (`module:`, `provide:`,
  `need:` its host rows, `step:`).
- `plugin.go` — `NewServer()` / `NewMeta()` /
  `CLIMain` and the `run` row surface.
- `cli.go` — `releasePackage`: it builds the packages of the call's argument definition and prints their paths.
- `pluginpackages.go` — the plugins a variant names: resolved through core's plugin closure to
  their candy nodes in the `node` store, resolved against the os node `--os` names.
  `pluginpackages_test.go` covers it through `plugintest`.
- `schema/release-package.cue` — the plugin schema: it imports
  `github.com/opencharly/spec/schema` for `schema.#CommandRow` and `schema.#Text`.
- `testdata/charly.yml` — the e2e packaging fixture.
- `internal/packagekit/` — the packaging library: the `packaging` node, the variant and
  format resolution, the nFPM configuration and build, the Arch architecture map.
- `.github/workflows/tag-on-merge.yml` — the CalVer tag at every merge commit.
- `README.md` — user overview only; never agent guidance.

## Load these skills first

- `/charly-internals:go` — the `charly release-package` packaging/release
  command reference (the plugin's user-facing surface: the CLI flags + the
  `packaging:` section it reads). Load before changing the command's argument definition or the
  packaging output.
- `/charly-internals:plugin` — the plugin authoring reference: the plugin
  candy (`module:`, `provide:`), the method-table server, the per-plugin CUE-schema contract. Load before touching the server or the schema.
- `/charly-internals:git-workflow` — before any git/PR action.

## Build / validate / test

- `go build ./...` at the repo root — compile the plugin module.
- `go test -count=1 ./...` at the repo root — the packagekit tests, the command's
  node-store tests through `plugintest`, the e2e (builds a real package per format and per
  variant), the publisher tests, the repository and schema tests through `plugintest` and
  the `params` tests; `-count=1` keeps the cache from hiding a manifest-only change.
- `charly box validate` at the repo root — the structural check (the candy +
  `module:`, `provide:` and `step:`, CUE schema).
- The merge gate is the **org-wide** `charly/pr-validator` (required check
  `validate / validate`, defined in `opencharly/.github`); this repo has **no**
  per-repo candy gate.

## Modify this repo

- Edit the `plugin-generate-packages:` plugin candy, the Go source, and
  `schema/release-package.cue` **together** — the schema is the served
  declaration surface.
- The packaging library lives here, in `internal/packagekit`: no other repository carries a
  second copy. Keep one implementation.

## Landing

- PR-only. Every change lands through a pull request; the org-required
  `charly/pr-validator` validates the diff and body and arms native auto-merge on
  PASS. Direct pushes to `main` are blocked.
- History is `git log`: one squash commit per PR, whose message is the PR title and
  body, at its CalVer tag.
- The authoritative rulebook is the umbrella `AGENTS.md` in
  `opencharly/opencharly` and `charly/AGENTS.md` in the charly repo. Do not
  restate its rules here.
