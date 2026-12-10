# HTML views

## Generated HTML application

Create a server-rendered starter with the HTML preset:

```sh
kranbelk new example-html --module example.com/acme/example-html --preset html
cd example-html
kranbelk test
kranbelk serve --watch
```

The preset generates:

| File | Responsibility |
| --- | --- |
| `app/views.km` | Loads and parses the `ViewSet` at startup |
| `app/controllers/home_controller.km` | Typed page data and Result handlers |
| `app/routes.km` | Named home/greeting routes, JSON health and HTML response policies |
| `resources/views/layouts/base.html` | Shared document layout |
| `resources/views/pages/home.html` | Page body with escaped greeting data |
| `tests/smoke.km` | HTML home, JSON health, missing route and method checks |

`GET /` renders a greeting; `GET /hello/:name` passes the route value through
typed page data and HTML escaping. `GET /health` remains JSON. Templates receive
data objects, rather than access to request or service objects. The layout uses
semantic HTML and contains no scripts, styles or external resources.

The generated routes install an enforced CSP with `default-src`, `script-src`,
`style-src` and `base-uri` set to `'none'`, `object-src` / `frame-ancestors` set
to `'none'`, and `form-action 'self'`. Responses use `Cache-Control: no-store`.
The normal providers also install security headers, request IDs, structured
logging and the 1 MiB request body limit. Adjust the CSP explicitly when adding
assets; see [HTTP policies](HTTP_POLICY.md#content-security-policy-and-nonces).

`registerRoutes` returns `Result<void>`. Missing files or template parse errors
stop startup, route listing and smoke tests before routes are installed. Rendering
uses the parsed startup snapshot; changing files does not mutate a running
`ViewSet`. `serve --watch` observes `.html` files and rebuilds/restarts the app.

Run the CLI or built executable from the application root. Deployment must
include `resources/views` alongside the application, preserving that working
directory. The default does not embed templates or add a public file server.
The API preset remains the default; this preset needs no Node toolchain,
database or session configuration. `--database sqlite|postgres|mariadb|mysql`
adds the same optional [SQL/GORM wiring](ORM.md#database-enabled-projects).

The starter has read-only pages. Adding authenticated forms and writes still
requires an explicit [session](SESSIONS.md), [CSRF](CSRF.md) and authorization
policy. The [HTML report tutorial](examples/feature-workflow/README.md#html-forms-and-owned-receipts)
connects session authentication, generated forms, SQLite Entity saves and queued
notifications in an isolated feature test. Run `sh scripts/test_html_preset.sh`
from the framework repository for the generated-app and real HTTP integration
tests.

## Rendering pages

`ViewSet` renders named pages with Go `html/template`. A page combines shared
layout and component templates with one page file. Files are read from an
`io/fs.FS`, so the application can choose a directory or an embedded filesystem.

HTML template registration now requires a patched stable runtime: Go 1.26.11+
on the 1.26 branch, or Go 1.27.4+ on newer supported branches. `addParsed` (also
used by `addPage`) refuses older/development/prerelease runtimes before execution.
This applies the same [security floor as HTML mail templates](NOTIFICATIONS.md#supported-template-runtimes)
for known contextual-escaping and standard HTTP server fixes. The module language level is not the
security toolchain floor; rebuild applications with a supported patched toolchain.

```kinmokusei
const views = createViewSet();
views.addPage("greeting", os.DirFS(templateRoot),
  "templates/shared/*.html", "templates/pages/greeting.html", "layout")?;

app.getNamedResult("greeting.show", "/hello/:name",
  (context: Context): Result<void> => {
    return views.render(context, 200, "greeting", GreetingViewData {
      title: "Hello",
      name: context.param("name"),
    });
  })?;
```

The shared glob can contain a `layout` definition and reusable component
definitions. The page file defines `body` or another template called by its
layout. Each registered page parses the shared files and its page file into an
independent template set, so different pages may define their own `body`.
Pass an empty shared pattern for a standalone page. `addParsed` accepts an
already parsed `*html/template.Template` for custom template functions and
clones it at registration; the application should finish configuring that
template before adding it.

`render` buffers the complete HTML before sending it. Parse or execution
errors return a Result error while the response remains uncommitted, allowing
the application's error handler to respond. A successful render sets
`Content-Type: text/html; charset=utf-8`. Rendering after a response was
committed, or with a status that cannot carry an HTML body, returns an error.
Template data is escaped according to its HTML context; application code must
not mark untrusted input as trusted `template.HTML`.

View registration and filesystem loading happen during application setup.
Templates are then safe to execute concurrently for separate requests.
There is no file watcher or automatic reload yet. See the runnable
[layout and component example](examples/views/main.km). From the repository
root, check it with:

```sh
KRANBELK_VIEWS_ROOT="$PWD/examples/views" KRANBELK_EXAMPLE_TEST=1 keika run examples/views/main.km
```

Use the same command without `KRANBELK_EXAMPLE_TEST=1` to serve the page on
`127.0.0.1:8080`. The explicit root is needed because `keika run` executes
the compiled application from a temporary directory. A separate
[form example](FORMS.md) renders restored input, validation errors, and
one-shot flash notices. Reusable form helpers and localization remain later M6 work.

Since Kinmokusei v0.4.10, `render` snapshots data to a detached JSON-compatible
graph before calling the reflective template engine. Templates use JSON field
names (for example `.title` for a native `title` property), including explicit
JSON tags. Numbers retain JSON number text rather than being rounded through
float64. Native references and verified-text storage are not exposed to Go.
Methods and trusted HTML wrapper types do not survive this JSON projection.

For a concrete Go DTO, custom template methods, or deliberately trusted wrapper
types, use `renderWith(context,status,name,execute)`. Its concrete callback receives
`(*html/template.Template, layout: bstring, io.Writer)` and returns `Result<void>`;
it can call `compiled.ExecuteTemplate(writer,layout,rawData)` at that typed call
site. The callback must obey normal Go boundary rules. Both paths keep status,
registration and commitment checks, buffer output, and discard partial HTML on
failure. Neither path automatically turns untrusted strings into trusted HTML.

## CSP nonce in a view

Install [`csp`](HTTP_POLICY.md#content-security-policy-and-nonces) before the
HTML route, with `nonceDirectives: ["script-src"]` (or selected style directives).
Obtain `context.cspNonce()?` in the handler and pass it as an ordinary view-data
field. Reference it explicitly on trusted elements, for example
`<script nonce="{{.nonce}}">...</script>`. Do not decorate untrusted HTML with it.

The middleware generates one value per request and shares it with enforced and
report-only headers. ViewSet preserves normal escaping and buffers output as
before. When nonce state is present, both render paths validate it and set
`Cache-Control: no-store` before sending HTML; invalid state discards buffered
output. Static/non-nonce pages retain their existing cache behavior. Keep other
middleware and deployment caches from reusing nonce-bearing HTML or serving a
304 with a new header and an old body. The runnable view example includes this
binding and verifies a fresh nonce on its next request.
