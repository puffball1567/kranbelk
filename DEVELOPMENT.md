# Development server, builds and error pages

Run the application's generated entrypoint from its project directory:

```sh
kranbelk serve --watch
kranbelk serve --watch --address 127.0.0.1:8081 --shutdown-grace 10s
```

`--watch` builds `app/main.km` with the configured `KEIKA` executable, then runs
the resulting application. The default address remains `127.0.0.1:8080`.
The address flag supplies `KRANBELK_ADDRESS` with the same precedence as ordinary
`serve`. Builds and application output use the command's standard streams.

The watcher uses a 250 ms polling interval and waits until observed changes have settled for
at least 300 ms before rebuilding. A burst of saves is coalesced. It waits for
the old application to stop before building the replacement, so restarting
temporarily interrupts HTTP service. A failed build leaves the server stopped
and waits for another source change. This also works when the initial build
fails. Changes observed during a build schedule another serialized build; a
known obsolete result is skipped before starting an application.

Build output goes to a private temporary directory removed after child processes
have exited. Compiler invocations are serialized within one watcher because
Kinmokusei shares generated output within a project. Run one watcher per project
and stop it before running other compiler commands in that same project.

## Watched inputs

The project directory is the watch root. Snapshots include file paths and content
hashes, so creation, deletion, renaming, and changes that preserve size or mtime
are detected. Included inputs are:

- `.km`, `.go`, `.html`, and `.tmpl` files.
- `go.mod`, `go.sum`, `go.work`, `go.work.sum`, `kinmokusei.toml`, and `kinmokusei.lock`.
- `.env` and `.env.*` files.

Hidden directories and directories named `node_modules`, `vendor`, `build`,
`dist`, or `coverage` are excluded at every depth. Root directories `frontend`,
`storage`, and `tmp` are also excluded. Symlink entries are skipped, and symlink
directories are not traversed. External modules and dependencies reached through
replacement paths outside the project require an explicit restart after editing.

Each snapshot accepts at most 8192 included files, 8 MiB per file, and 64 MiB in
total. An initial scan failure stops the command. A later scan failure reports
one generic diagnostic and retries scanning; a running application can continue
while scanning recovers. The watcher does not print file contents or `.env`
values. The compiler and application retain their own diagnostic output.

Backend watching alone does not start the frontend, build frontend assets, or
add static asset serving.

## Frontend development server

After installing the frontend dependencies, start both development servers from
the project root:

```sh
kranbelk serve --watch --frontend
```

`--frontend` runs `npm run dev` in `frontend/` while the backend builds and runs.
It can also be used without `--watch` for a single backend build. Without this
flag, `serve` keeps its backend-only behavior. No packages are installed and no
production assets are built by either development mode.

The CLI requires a regular `frontend` directory and `frontend/package.json`,
with at most 1 MiB of JSON metadata and a nonempty string `scripts.dev`.
Invalid metadata fails before either tool starts and does not expose its
contents. `KRANBELK_NPM_BINARY` selects the executable accepting `run dev`;
relative executable paths are resolved from the project root before changing
the child working directory. The project owns the dev script and its listening
address. The generated Vite configuration uses a local development server and
proxies `/api` to `127.0.0.1:8080`; edit that configuration when using a different
backend address. The CLI does not rewrite proxy configuration.

With `--watch`, backend edits restart only the backend. The frontend remains
running, including while a failed backend build waits for another edit. Without
`--watch`, a backend build failure ends the command. An independent exit of
either server ends the command and stops its peer; nonzero exits and cleanup
failures are preserved. A frontend exit also cancels an active backend build.
Both tools share the command's standard streams; process startup does not imply
that either HTTP listener is ready.

Ctrl+C/SIGTERM is forwarded to all active direct children before waiting. They
share one `--shutdown-grace` deadline; expiry or a second signal forces the
remaining children to stop and returns failure. The CLI waits for its children
before removing backend build output. Package managers, dev scripts, compilers,
and applications own the shutdown of their descendants; this is not a process
tree supervisor. Use the project's package-manager command separately when
independent frontend/backend lifetimes are desired.

## Frontend asset builds

After installing the project's Node dependencies with its package manager, build
the frontend from the project root:

```sh
kranbelk assets:build
```

This runs `npm run build` with `frontend/` as its working directory. The CLI adds
no dependency-installation step. The project owns its build script and output
directory; the React preset's script produces `frontend/dist`.

To build frontend assets and then the backend executable in one command:

```sh
kranbelk build --frontend --output build/server
```

The frontend must succeed before the backend build starts. A frontend validation
or build failure skips backend compilation. If backend compilation later fails,
frontend artifacts remain. Ordinary `kranbelk build` builds the backend alone
and works without a frontend directory or npm.

`frontend` must be a directory and `frontend/package.json` a regular file;
symlinks at these two boundaries are refused. The metadata must be a JSON object
of at most 1 MiB with a nonempty string `scripts.build`. Validation failures do
not print metadata contents. Build-tool output is forwarded unchanged.

Set `KRANBELK_NPM_BINARY` to choose an executable accepting `run build` arguments.
Relative executable paths are resolved from the project root before changing
the child working directory. The CLI launches the tool directly with separate
arguments. Project build scripts retain their normal package-manager behavior.

Both commands accept `--shutdown-grace` (default `10s`, positive duration).
Signals are managed across the whole build sequence. An interruption stops the
remaining steps even if the active tool handles it and returns success. The CLI
forwards Ctrl+C/SIGTERM, waits for the direct child, and fails on grace expiry,
a second signal, or a tool error. Compilers and build scripts own shutdown of
their descendants. This also applies to the backend compiler in ordinary
`kranbelk build`.

Building assets does not add HTTP routes or embed them in the backend executable.
Configure [static file serving](README.md#static-files) or a web server for the
generated bundle and the application's client-side routing policy.
For an immutable snapshot with explicit page routes and bounded asset delivery,
use [FrontendBundle](FRONTEND.md).
New React presets can enable that wiring with `KRANBELK_FRONTEND_DIR` in `.env`
or the process environment; see [generated frontend configuration](FRONTEND.md#generated-react-applications).

## Shutdown and failures

Ctrl+C or SIGTERM is forwarded to the active application or compiler. A restart
signals the previous application with Ctrl+C and waits for it to exit. Honor
these signals in custom entrypoints, as the generated entrypoint does.
`--shutdown-grace` must be positive; it defaults to 10 seconds. Grace expiry or
a second shutdown signal forces termination, waits for the direct child, and
returns failure. On platforms where signal forwarding is unsupported, the child
is terminated and the command reports failure.

An application that exits independently ends the watcher with its exit result.
A nonzero exit while stopping the old application also fails the watcher.
The command manages its direct compiler/application children; descendants
launched by a compiler or application require their own shutdown handling.

Ordinary `kranbelk serve` keeps its existing single-build behavior. Use a built
application with the deployment's process manager for production operation.

## Authenticated development error pages

`DevelopmentErrorPage` plugs into `app.onError` explicitly. Its default options
are disabled with environment `production`. An enabled factory requires the
exact environment `development`, a developer authorization callback and a
callback selecting the diagnostic text:

```kinmokusei
let options = defaultDevelopmentErrorPageOptions();
options.enabled = true;
options.environment = "development";
const page = createDevelopmentErrorPage(options,
  (context: Context): Result<boolean> => { return developerAccess.permitted(context); },
  (failure: error): Result<DevelopmentErrorDetails> => {
    if (!errors.Is(failure, storageUnavailable)) { return fail(failure); }
    return ok(DevelopmentErrorDetails {
      title: "Order save failed",
      message: "The repository rejected the update.",
      hint: "Check the configured database.",
    });
  })?;
app.onError(page.handle);
defer page.close();
```

Import `Context`, `DevelopmentErrorDetails`, `createDevelopmentErrorPage` and
`defaultDevelopmentErrorPageOptions` from Kranbelk. Here `developerAccess`,
`storageUnavailable` and the `errors` import belong to the application. Register
the error handler before serving. No diagnostic route, credential, global error
store or automatic environment switch is added. Enabled configuration outside
`development` is rejected; direct construction with unsafe settings stays disabled.
The environment label comes from trusted configuration, not deployment detection.

The [native example](examples/development-errors/main.km) demonstrates classified
errors, authenticated local HTML, JSON/remote fallback and shutdown:

```sh
GIN_MODE=release keika run examples/development-errors/main.km
```

The page handles Result failures and errors registered on the native request
context. It preserves status 500 and shows only application-selected title,
message and hint, plus the method and static registered route pattern/name.
It never calls the original error's `Error()` to construct the page and does not
add raw URLs, IDs, headers, cookies, bodies, source files or stack traces. The
application owns the safety of its selected text. Classify failures and select
safe hints instead of returning raw database/credential error messages. Unhandled
panics retain the existing native recovery behavior; this feature does not capture
or display panic payloads or stacks.

Before calling either callback, the handler requires an actual loopback socket
peer and loopback Host, with the same browser Origin/Fetch Metadata checks as the
[profiler inspector](PROFILING.md#authenticated-loopback-http-inspector).
Forwarded headers and trusted-proxy configuration do not relax these checks.
Authorization is checked for each failing request. Nonlocal/unauthorized access,
a canceled request, callback failure, invalid details or a disabled/closed page
falls back to the generic JSON 500. Authorization and description failures are
not added to the request's errors or rendered. Original error recording, access
logs and profiler samples remain intact.

HTML requires one Accept header up to 4096 bytes and at most 32 media ranges,
with an explicit positive `text/html` preference exceeding JSON/wildcard weights.
Quality values must follow the 0–1 syntax with at most three fractional digits.
JSON wins ties; absent, duplicate, malformed or wildcard-only Accept headers
receive the generic JSON response. Normal browser navigation prefers HTML;
API/fetch callers can request JSON explicitly. The selected representation is
not cached. Application middleware must preserve the diagnostic no-store/CSP
policies and avoid overwriting the selected response content type.

Diagnostic text is escaped HTML, with invalid UTF-8 replaced for display. Title
is nonblank and at most 160 bytes; message is at most 8192 bytes and hint at most
2048 bytes. Static route metadata is bounded to the profiler's 32/512/128-byte
method/pattern/name limits. Invalid output falls back without partial HTML.
The complete document uses static styles with no scripts, links or external
resources, sandboxed CSP, DENY framing, nosniff, no-referrer and same-origin CORP.
Inherited CORS exposure headers and cache validators are removed. Already written
responses, including responses written by callbacks, are preserved.

Options are copied at construction. `enabled()` reads current availability;
`close()` is permanent, idempotent and safe alongside concurrent requests. A
later request receives generic JSON after close. A response already captured
may finish, and previously delivered pages cannot be revoked. Callbacks own
synchronization and cancellation of their external work. Disabling the page
does not change the application's business logic, and custom `onError` behavior
is restored by explicitly replacing/resetting that handler during setup.

Core normal/race tests cover configuration, negotiation, output/privacy bounds,
callback failures, concurrent close and error observability. The standard suite
checks/runs the native example. `sh scripts/test_profile_browser.sh` also checks
the error page's desktop/mobile display, escaped labels, expired authentication
and close, alongside the profiler regressions. This browser fixture's fixed
HttpOnly credential and maintenance controls are test-only and are never
installed in generated applications.
