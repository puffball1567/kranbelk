# HTML form workflow

The [runnable form example](examples/forms/main.km) connects named routes,
`ViewSet`, typed form binding, server-side session flash, and URL-encoded form
CSRF. It demonstrates a POST/redirect/GET flow without requiring a browser
script. Run its HTTP checks from the repository root:

```sh
KRANBELK_FORMS_ROOT="$PWD/examples/forms" KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release keika run examples/forms/main.km
```

For a generated HTML/SQLite app, the
[report workflow](examples/feature-workflow/README.md#html-forms-and-owned-receipts)
continues through authenticated sessions, CSRF, generated request classes,
scoped Entity transactions, owned receipt pages and queued mail. Run
`sh scripts/test_feature_workflow.sh html` for its in-process integration test.

For a generated application, create the typed DTO and URL-encoded body adapter:

```sh
kranbelk make request Draft --source form --fields 'title:string'
```

Use it with the same validation/flash/CSRF composition below. It reads body
fields without query fallback, rejects repeated declared fields and unsupported
media types, and leaves business rules explicit. See
[request source generation](REQUEST_VALIDATION.md#generate-form-query-and-uri-requests).

The example GET starts an anonymous session if needed, takes a one-shot feedback
record through `takeFormFeedback`, and renders the form. Its action comes from `app.urlFor("draft.submit", …)`;
the POST redirect comes from `app.urlFor("draft.form", …)`. A hidden `_token` field
contains the current session's CSRF token. The POST route authenticates the
session, calls `csrfForm(defaultFormCSRFOptions(), …)`, then uses
`validatedFormRequest` to bind `DraftInput` and validate the title before the
success callback. See [REQUEST_VALIDATION.md](REQUEST_VALIDATION.md).
An optional [message catalog](LOCALIZATION.md) chooses English or Japanese
from `Accept-Language` for the validation error, success notice, and page
`lang` attribute; the catalog does not alter the form wrapper's contract.

On invalid input, the POST stores the entered title and one error in a single
server-side flash value through `putFormFeedback`, then redirects with status 303. The redirected GET
consumes that value atomically and renders it through `html/template`, which
escapes input in the HTML attribute and error/notice text. The next GET has no
old input or error. A valid submission follows the same redirect path with a
one-shot success notice. The example acknowledges a draft; it does not persist
one. Its feedback record is limited by the memory store's flash bounds and
deliberately omits inputs over 1,024 bytes.

The HTTP checks cover initial form rendering, named action/redirect URLs,
missing and cross-session CSRF tokens, invalid input restoration, HTML
escaping, one-shot feedback, session isolation, and success notification.
They also cover translated validation and success after redirects.
`SessionManager` sets `Cache-Control: no-store` on these pages. The example
selects an insecure cookie solely for its local HTTP test client; production
applications should retain the secure session defaults.

`SessionFlashStore` keeps one-shot feedback independent of the authentication
store. `MemorySessionStore.flashAdapter()` is the default implementation;
another store can supply atomic `put` and `take` callbacks. Both form helpers
take a typed feedback record and a session, use the request context, reject
invalid keys or JSON larger than 16 KiB, and return backend or JSON errors.
`takeFormFeedback<T>` requires a final `(payload: byte[]) => Result<T>` decoder,
and returns the supplied fallback when no value exists. The decoder reads fresh
raw storage and constructs the feedback value without mutating the fallback.
Invalid decoder configuration is rejected before consuming the flash entry.
Encoding uses `jsonSnapshot`, whose errors are text-only. A
successful take consumes the value, even if its JSON is malformed. Put the
input fields, validation errors, and notice in one record so the redirected GET
receives a consistent snapshot. Treat the record as untrusted when rendering:
`ViewSet` escapes it in HTML. `validatedFormRequest` handles binding and rule
sequencing; the route still configures CSRF middleware and supplies the invalid
input flash/redirect callback. Flash helpers do not implicitly save all input.

This is an explicit composition example. Multipart forms and account-backed authorization
are still M6 work. A separate [SQLite notes example](examples/notes/README.md)
persists authenticated HTML and JSON CRUD through the same repository. See [CSRF.md](CSRF.md) for token transport,
[SESSIONS.md](SESSIONS.md) for flash lifetime, and [VIEWS.md](VIEWS.md) for
template escaping.
