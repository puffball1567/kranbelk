# Contributing to kranbelk

## Branch and release workflow

- `devel` is the default development branch; `main` contains released code.
- Start feature and fix branches from the current `devel`, and open pull requests
  against `devel`. Integrate through GitHub pull requests, not local merges or
  direct pushes to protected branches, then synchronize your local `devel`.
- Keep `devel` green. Development pull requests and pushes to `devel` run the
  existing full CI suite. The required `test` check fails if a required job fails
  or is unexpectedly skipped.
- Release through a separate pull request from this repository's `devel` to
  `main`. The release check requires the exact current `devel` HEAD to have a
  successful push run of `.github/workflows/ci.yml`, reusing that tested result
  instead of repeating the full suite.
- Merge release pull requests with a **merge commit**. Do not squash or rebase:
  preserving ancestry keeps subsequent releases and synchronization consistent.
- Create version tags from `main` only after the release pull request is merged.
  Version tags run the full CI suite.
- For an urgent released-code correction, create `hotfix/*` from `main` and open
  a pull request to `main`. Hotfixes run the full CI suite and use a merge commit.
  Afterward, synchronize `main` back into `devel` through another pull request,
  which runs the full suite.
- Pull requests to `main` must originate from this repository's `devel` or
  `hotfix/*`. Forks contribute through `devel`; fork branches cannot promote
  directly to `main`.
- Protected branches require pull requests, successful required checks, resolved
  review conversations, and protection against deletion and force pushes.
  `devel` also requires one approval and approval of the latest push; `main`
  accepts merge commits only and requires `Require devel source` in addition to
  `test`. Administrative bypass permissions do not replace this contribution flow.

## Validation

Follow the toolchain requirements in [README.md](README.md). Run the branch
policy self-test and the existing project tests before opening a pull request:

```sh
sh scripts/branch_flow.sh self-test
sh scripts/test.sh
```

Kinmokusei compiler invocations for the same project share its generated-Go
directory. Serialize those invocations. When running server integration scripts
concurrently, first build one CLI and pass its absolute path through
`KRANBELK_CLI_BINARY`; the Entity scripts then use their isolated fixtures.

`scripts/test_core.sh` runs the core suite independently, including coverage
filter self-tests. The implementation profile retains the 98% threshold while
excluding compiler-owned glue and test scenarios; the raw emitted-Go profile is
also reported. Do not exclude framework native implementations or constructor logic to
raise coverage. Native generic behavior must be entered through concrete source
factories; public Go projections do not establish native text/nullability proofs.

The filter also recognizes compiler-inserted non-null parameter/result/storage
panic bodies by their exact diagnostic and nil-check AST shape. It excludes only
those branch counters, using line and column bounds. Constructor assignments,
native implementation statements, ordinary validation/error paths, source-written
assertions, and application-owned panic calls remain counted. Unknown generated
forms remain counted until reviewed. Raw profile counters are never rewritten;
report raw and implementation percentages together. Keep the filter self-tests
covering these retention rules when changing compiler support.

Repeated-build integration fixtures use `scripts/compiler_cache.sh`. Each
fixture must keep its external dependency snapshots and selected compiler
immutable. The cache hashes local Kinmokusei/Go source and dependency manifests
and locks; symlinked source and Go embedded inputs use the real compiler without
caching. Runtime configuration and templates remain runtime inputs. Watch tests
continue using the real compiler directly. Run `go test ./scripts/compiler_cache`
when changing these fixtures; the standard suite runs this self-test too.

Keep pull request descriptions focused on behavior changes and validation
results. Explain compatibility changes and update affected examples and docs.

## Contribution license

Unless explicitly stated otherwise, contributions are provided under the
[Apache License 2.0](LICENSE). Submit only work you have the right to license.
