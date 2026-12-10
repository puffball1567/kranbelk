# Named routes, URL generation, and metadata

An application can name a route while registering it, then generate its
root-relative URL from that name. This keeps redirects and links tied to the
route definition when its path changes.

```kinmokusei
const notes = app.group("/notes");
notes.getNamedResult("notes.show", "/:id", (context: Context): Result<void> => {
  context.text(200, context.param("id"));
  return ok();
})?;

app.getNamedResult("notes.link", "/link/:id", (context: Context): Result<void> => {
  let values = makeMap[bstring, bstring]();
  values["id"] = context.param("id");
  const location = app.urlFor("notes.show", values)?; // /notes/42 for id=42
  context.redirect(303, location);
  return ok();
})?;
```

The same name table is shared by an application and its nested groups. A group
can call `urlFor` as well. `getNamed` accepts an ordinary void handler;
`getNamedResult` and `postNamedResult` accept Result handlers. For other methods,
use `handleNamed(name, method, path, handler)` or `handleNamedResult(...)`.
Registration returns `Result<void>` so invalid or duplicate names fail during
configuration, before serving requests.

Names are case-sensitive, unique across the application, at most 128 ASCII
characters, and must start with a letter. Later characters may be letters,
digits, `_`, `.`, or `-`. Named paths support whole-segment `:parameters`,
including parameters in a group prefix, and one final `*catchAll` segment.
An ordinary route may still use Gin's full path syntax without a name.

`urlFor(name, values)` requires exactly the parameters in the path. It returns
an error for an unknown name, a missing or extra value, an empty value, a dot
segment, a slash/backslash, or a control character for ordinary `:parameters`.
Values such as Unicode,
spaces, `?`, `#`, and `%` are escaped as one URL path segment. The result is a
root-relative path, not an absolute URL or a URL with query parameters. For a
route without parameters, pass `nil` or an empty map.

## Route metadata

`app.routes()` returns snapshots with `method`, `path`, `handler`, and `name`.
The name belongs to the registered HTTP method and full path pattern, including
group prefixes. GET and POST on the same pattern can have different names.
Anonymous routes, including routes registered directly on the native engine,
have an empty `name`. Editing a snapshot does not change registration.

```kinmokusei
app.getNamed("notes.index", "/notes", (context: Context): void => {
  context.text(200, context.routeName()); // notes.index
})?;
for (const route of app.routes()) {
  fmt.Println(route.method, route.path, route.name);
}
```

Import `fmt` from Go's `fmt` package for the listing above.
`Context.routeName()` is available before application/group middleware and in
handlers and error renderers. It stays associated with the matching route when
middleware aborts or a handler fails. Anonymous routes and unmatched 404/405
requests return `""`. Automatic native redirects and allowed-host refusals run
outside the handler chain, so they do not expose a handler context or emit an
access-log snapshot.

The value comes from registration, independently of query parameters, headers,
cookies, or `setRequestString` values. Native context/engine access remains a
trusted escape hatch. A route name identifies a handler; application
authorization rules still decide whether a caller may use it. Configure routes
before serving. Native route-conflict rules still apply; a failed native
registration does not publish a new metadata name for an existing handler.

`RequestLog.routeName` captures the configured name when the handler chain
begins. Generated access logs include it as `route_name`, alongside the
registered `route` pattern, without parameter values or query data. New generated
entrypoints also append the name to `kranbelk routes` output when present:

```text
GET      /notes  notes.index
GET      /health
```

Anonymous rows retain their previous format. Existing applications can add
`route.name` to their own listing and `entry.routeName` to their logging module;
the generator does not rewrite existing entrypoints.

## Catch-all paths

A final `*path` captures the remaining hierarchy, as in `/assets/*path`.
Use the existing `urlFor` or `urlForQuery` API with that parameter's string:

```kinmokusei
app.getNamed("assets.show", "/assets/*path", handler)?;
const values = makeMap[bstring, bstring]();
values["path"] = "manuals/金木犀 ?#%.txt";
const location = app.urlFor("assets.show", values)?;
// /assets/manuals/%E9%87%91%E6%9C%A8%E7%8A%80%20%3F%23%25.txt
```

The wildcard must occupy the whole final pattern segment and have a nonempty
identifier using the same rules as ordinary parameters. Duplicate parameter
names, repeated/nonterminal wildcards and partial segments such as `file*path`
return configuration errors before registration. Gin's existing route-conflict
rules still apply; configure routes before serving.

Each value segment is [path-escaped](https://pkg.go.dev/net/url#PathEscape)
independently while `/` separators retain the hierarchy. Input is unescaped data,
not a pre-escaped URI. For example `%2e%2e` is treated as a literal filename and
becomes `%252e%252e`; it is not decoded into `..`. Protocol bytes, including
non-UTF-8 bytes, retain their values after one HTTP decode.

Both `manuals/file.txt` and `/manuals/file.txt` generate the same URL. The single
optional leading `/` accepts the default Gin catch-all value from
`Context.param("path")` directly. That reader retains Gin's leading slash
([Gin parameter contract](https://github.com/gin-gonic/gin/blob/v1.12.0/docs/doc.md#parameters-in-path)).
An explicit `""` or `"/"` generates `/assets/` and the handler receives `/`.
The wildcard key is still required; omitting it is an error. A single trailing
slash is preserved, so `manuals/` generates `/assets/manuals/`. Root patterns
such as `/*path` still produce one leading slash, never a protocol-relative URL.

Generation refuses backslashes, ASCII controls including DEL, `.`/`..` segments,
multiple leading slashes and empty interior segments. It rejects ambiguous
input rather than cleaning or resolving it. Names/values are not reflected in
catch-all value-validation errors, and failures return no partial URL.

| Bound | Contract |
| --- | --- |
| Input remainder | At most 4096 bytes after removing one optional leading slash; a trailing slash counts |
| Hierarchy | At most 64 nonempty segments; an optional final slash does not add a segment |
| Encoded remainder | At most 8192 bytes, including interior/trailing separators and percent expansion; excludes the route prefix and query |

These rules apply to URL generation. They do not filter incoming requests or
authorize access to files/resources. Validate incoming resource keys and use the
[storage boundary](STORAGE.md) for actual file access. Do not decode generated
path values a second time. Application-owned route prefixes, ordinary `:values`,
server/proxy URL limits and native Gin escape-hatch settings retain their own
contracts. Query generation composes with catch-alls using its separate bounds.
The [runnable example](examples/named-routes/main.km) echoes the captured path;
it does not serve files.

## Query parameters

`app.urlForQuery(name, pathValues, query)` generates a named URL with an
explicit query map. Application-owned groups have the same method and share
the application name table. The existing path rules still apply; query values
cannot supply a missing path parameter or replace one with the same name.

```kinmokusei
const values = makeMap[bstring, bstring]();
values["id"] = "42";
const query = makeMap[bstring, bstring[]]();
query["page"] = ["2"];
query["q"] = ["Go + Gin"];
query["tag"] = ["web", "金木犀"];
const location = app.urlForQuery("notes.show", values, query)?;
// /notes/42?page=2&q=Go+%2B+Gin&tag=web&tag=%E9%87%91%E6%9C%A8%E7%8A%80
```

Keys are sorted bytewise for stable output. Each key's array retains its order,
including duplicates and empty strings. `query["tag"] = [""]` emits `tag=`;
an empty/nil array omits the key. An empty/nil map or a map containing only
omitted keys returns the path without a `?`. Input maps/arrays are not modified
or retained by the generator. Callers must not mutate them concurrently with a
generation call; read-only sharing across calls is supported.

Names and values use [query escaping](https://pkg.go.dev/net/url#QueryEscape),
separately from path-segment escaping. Spaces become `+`; literal plus signs,
`&`, `=`, `#`, `%`, semicolons and URL punctuation are escaped as data. The
generator does not treat values as pre-escaped input or decode them first.
Protocol `bstring` values retain arbitrary bytes, including non-UTF-8 bytes;
applications validate domain text with `string(raw)` when needed. Bracketed
names such as `filter[tag][]` are literal query keys, without nested-object or
PHP-style array conversion by Kranbelk.

| Bound | Contract |
| --- | --- |
| Distinct keys | At most 128, including keys whose arrays are omitted |
| Key | 1–128 bytes; ASCII controls, including DEL, are refused |
| Values | At most 512 array entries across all keys |
| Individual value | At most 4096 bytes; empty values accepted; ASCII controls refused |
| Encoded query | At most 8192 bytes, including `=`, `&` and percent-escape expansion, excluding the path and `?` |

Validation is bounded before building the final query. Every supplied key is
validated even when its array is empty. A validation error returns no partial
URL and does not reflect keys or values in query-validation errors. The bounds
apply to generation, not the existing `urlFor` API or incoming requests. Select
server/proxy URL and header limits for deployment. Encoding data does not grant
authorization or replace domain validation.

## Reading repeated values

`Context.queryAll(name)` returns all parsed values in request order:

```kinmokusei
const tags = context.queryAll("tag");
context.json(200, { tags: tags });
```

An absent key returns an empty array. A present empty value remains `""` in
the array. Each call returns a fresh array; changing it cannot change later
`query`, `queryOr` or `queryAll` reads. Existing single-value methods retain their
behavior, including empty-string versus fallback selection.

This uses the same Gin/Go query parser as the single-value methods. It does not
apply generator bounds, report malformed query encodings, validate text, or
interpret bracketed names. Use the [typed request-validation pipeline](REQUEST_VALIDATION.md)
for application input rules.

The runnable [Kinmokusei example](examples/named-routes/main.km) verifies a
query-bearing redirect, reading repeated tags, and current-route metadata.
[Views](VIEWS.md) and [forms](FORMS.md) can consume these named URLs.
