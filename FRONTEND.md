# Serving a frontend bundle

`createFrontendBundle(directory)` loads public build output into an immutable
snapshot. Register its page and file handlers explicitly alongside API routes:

```kinmokusei
import { Application, Context, createApplication, createFrontendBundle, createRequestHandler } from "kranbelk";

function application(): Result<Application> {
  const frontend = createFrontendBundle("frontend/dist")?;
  const app = createApplication();
  app.getResult("/", createRequestHandler(frontend.index));
  app.getResult("/reports/:id", createRequestHandler(frontend.index));
  app.get("/api/hello", (context: Context): void => {
    context.json(200, { message: "Hello" });
  });
  app.notFoundResult(createRequestHandler(frontend.serve));
  return ok(app);
}
```

The bundle methods accept `Context | null` and reject a missing context with a
Result error. `createRequestHandler` adapts them to route callbacks, which receive
a required `Context`; it preserves responses and Result errors.

Register `createRequestHandler(frontend.index)` in place of the generated home route when wiring a
generated application. Gin's existing duplicate-route rules still apply.
The [runnable example](examples/frontend-bundle/main.km) serves a small HTML/JS
bundle and fetches an API greeting on the same origin.

```sh
KRANBELK_FRONTEND_ROOT=examples/frontend-bundle keika run examples/frontend-bundle/main.km
```

## Route ownership

`index(context)` sends the captured `index.html` for an explicitly registered
page route. Register client-side pages or a chosen page subtree such as
`/app/*path` using this handler. The bundle adds no implicit SPA catch-all.

`serve(context)` selects a captured file using the decoded request URL path;
`/` selects `index.html`. Query parameters do not choose files. It accepts only
GET/HEAD, and an absent or refused path returns 404 with `Cache-Control: no-store`.
Directory listings, path cleaning, and a second URL decode are not performed.
Hidden path segments, dot traversal, backslashes, ASCII controls, and `.map`
entries are refused. Public path names follow `io/fs.ValidPath` rules, including
valid UTF-8; asset contents retain their original bytes.

Using `app.notFoundResult(createRequestHandler(frontend.serve))` lets registered API/controller routes
take precedence. Unregistered API and page URLs retain 404 when no public file
matches them. Known routes still use normal method-not-allowed handling.
Every included file becomes public through this handler; the directory must
contain only public build output.

`notFoundResult` accepts a Result-returning fallback. Errors enter the application's
existing error renderer and access-log flow. Like `notFound`, it replaces the
current application fallback; a later fallback registration replaces it.
Global middleware still applies. Already committed or aborted responses remain
unchanged. Explicit page routes keep their normal route/name metadata; files
served through the fallback have empty route/name fields in access logs and
do not add one route-table entry per file.

## Loading and lifetime

The directory factory reads through `os.Root` and closes the filesystem root
before returning. `createFrontendBundleFromFS(files)` accepts an application-owned
`fs.FS`, including an embedded filesystem, with the same snapshot rules.
Loading requires a regular `index.html` and either succeeds completely or returns
an error without a usable bundle. Validation/read errors omit file contents and
filesystem paths.

Hidden entries and `.map` entries are omitted, including their subdirectories.
Other non-regular public entries, including symlinks, fail loading. The application
owns the supplied filesystem and must keep it unchanged while loading.

| Bound | Limit |
| --- | --- |
| Included public files | 8192 |
| Individual file contents | 8 MiB |
| Total captured contents | 64 MiB |

These bound the captured contents; loading also uses temporary buffers and file
metadata. The snapshot owns its bytes, has no open filesystem resource to close,
and supports concurrent responses with independent read cursors. Later edits,
deletion, or replacement of build files do not change an existing bundle.
Create a new bundle or restart the application to publish a new build.
Backend `serve --watch` continues to exclude the frontend build directory.

## HTTP responses

Each file has a strong content-derived ETag. MIME types, Last-Modified when
available, HEAD, byte ranges, and conditional requests use Go's `ServeContent`.
Responses set `X-Content-Type-Options: nosniff`. The entry page uses
`Cache-Control: no-cache`; other assets use
`Cache-Control: public, max-age=0, must-revalidate`. No filename-hash convention
or compressed variant is inferred. Native HTTP errors such as an invalid byte
range retain the standard library's error/header behavior.

The bundle serves stored bytes. Application CSP should match the built markup;
per-request template values/nonces are not inserted. Larger or streamed files
can use the existing [static file routes](README.md#static-files).

Build assets first using [the CLI build commands](DEVELOPMENT.md#frontend-asset-builds),
then load the resulting directory. Building does not register these routes or
embed the directory in the backend executable.

## Generated React applications

New React presets include an editable `app/frontend.km`. After building assets,
enable delivery in the project's `.env`:

```dotenv
KRANBELK_FRONTEND_DIR=frontend/dist
```

The process environment overrides `.env`. If the key is absent from both, the
generated home controller continues to return JSON. An explicitly empty or
whitespace-only value is an error. Paths are used as configured, relative to the
application's working directory when not absolute. Configuration is read during
route registration; changing it does not change an already registered bundle.

When enabled, the generated module loads the snapshot, mounts its entry page at
`/`, and installs the file fallback. The health endpoint, `/api/hello`, and other
API routes in `app/routes.km` remain registered. Provider middleware, request
IDs, security headers and logging still apply. Add explicit client-side page
routes in `configureFrontend`, next to the generated root registration.

Missing or invalid output fails registration and startup. `kranbelk routes` and
`kranbelk test` also load and validate the configured frontend; build the output
first. Run these commands from the project root so `.env` and relative output
paths match server startup. The generated smoke test checks HTML for an enabled
frontend and the original JSON home response otherwise, while retaining
health/404/405 checks.

New React `registerRoutes` functions return `Result<void>`; main, provider boot,
and smoke callers propagate that result. API presets retain their existing void
registration contract and do not generate `app/frontend.km`. Existing projects
are not rewritten: use the manual wiring above, or adopt the generated module
and update registration/callers together. This configuration does not start Vite
or install an implicit SPA catch-all.

The [React/SQLite report tutorial](examples/feature-workflow/README.md#react-reports-and-cookie-authenticated-json)
builds this preset into a cookie-authenticated form with JSON CSRF, string IDs,
owned receipts and queued/pending notification results. It shares Entity services
with the API and HTML examples. Its client blocks another submit after an unknown
save result and implements no application retry loop. The opt-in Chrome test
also drops a response after the backend commits, checks persistence and duplicate
prevention, and captures desktop/mobile screenshots. It distinguishes one
application fetch from Chrome transport replay after abrupt disconnection.
The example now saves operation keys with the Entities in one transaction;
matching replays return the saved ID without repeating hooks, while different
input for the same owner/key returns 409. Unknown outcomes can be checked by
GET or pending-key URL reload. A separate two-process/restart test verifies
persistence. This SQLite service/repository example is opt-in; it does not add
generic response caching to existing applications. Login, receipt retention and
durable notification delivery remain application choices.
