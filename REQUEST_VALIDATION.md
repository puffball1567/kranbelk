# Request validation

Kranbelk combines request binding, application-owned validation rules, and a
typed route handler. The validator remains optional; the examples below use
`km-validate v0.3.0`.

Request configuration callbacks explicitly allow `null` so incomplete
configuration returns a Result error before registration or request work. This
includes `RequestInput<T>.read`, validation rules, invalid-input handlers, and
accepted-input handlers. `createRequestInput` also accepts a missing reader or
constructor; its `read` callback rejects either omission before invoking either
stage. Invoked callbacks still receive a required `Context` and typed input.

## Generate a typed JSON request

Inside a generated application:

```sh
kranbelk make request CreateReport --fields 'title:string,count:int'
```

This creates `app/requests/create_report_request.km` with a public
`CreateReportRequest` class and `inputCreateReportRequest()` factory. Its
constructor has explicit `title: string` and `count: int` parameters, so the
value can also be constructed directly in application code or tests. The raw
decoder storage stays private and is newly allocated for every request.

Register it with the existing validation wrapper:

```km
import { Context, validatedJSONRequest } from "kranbelk";
import { CreateReportRequest, inputCreateReportRequest } from "./requests/create_report_request";

app.limitBody(4096)?;
const submit = validatedJSONRequest<CreateReportRequest, bstring>(
  inputCreateReportRequest(),
  (context: Context, input: CreateReportRequest): Result<bstring[]> => {
    if (len(input.title) == 0) { return ok(["title_required"]); }
    if (input.count < 0) { return ok(["count_nonnegative"]); }
    return ok([]);
  },
  (context: Context, input: CreateReportRequest): Result<void> => {
    context.json(201, { title: input.title, count: input.count });
    return ok();
  })?;
app.postResult("/reports", submit);
```

The generator supplies transport typing and checked text construction. Required
fields, ranges, authorization, normalization and database lookups remain explicit
application rules. It does not normalize accepted field values.
With `validatedJSONRequest`, invalid JSON/types, unknown fields and trailing
values fail before rules; rule issues return 422 and skip the handler. Apply
authentication, authorization, CSRF when appropriate, and body limits as usual.
`Context.bindJSONStrict(inputCreateReportRequest())` is also available when the
application owns the response flow. Passing a JSON adapter to a form/query/URI
binder fails. Generate a matching adapter with `--source` for those transports.

Supported field types are `string`, `boolean` (`bool` alias), `int`, `int64`,
`uint64` and `float64`. Text is decoded into private raw byte-oriented strings
and then passed through checked `string(...)` construction. Numeric/bool types
use the decoder's normal type/range checks. `int` follows the target architecture;
choose `int64` for a fixed signed width. Missing scalar fields have zero values.
This schema does not preserve presence/null distinctions; use a custom raw DTO
and adapter when those distinctions matter. The standard decoder's duplicate-key
and case matching behavior is unchanged.

Namespaced names such as `Reports/CreateReportRequest` generate
`app/requests/reports/create_report_request.km`; the `Request` suffix is optional.
Field names are normalized to camelCase (`first_name` becomes `firstName`,
including its JSON key). Names must start with an ASCII letter and contain only
ASCII letters, digits or underscores, with at most 64 characters. Reserved names
and duplicates after normalization are rejected. The schema accepts 1–64 fields,
at most 8192 bytes, with exactly `name:type` entries. Arrays, nested objects,
nullable fields and modifiers such as `:required` need an application-owned
adapter or validation; they are not generated. Existing files require explicit
`--force`, and invalid field definitions are rejected before writing.

The [generated SQLite workflow](examples/feature-workflow/README.md) uses this
request with authentication, Entity transactions, commit-time events and queued
notification delivery. Run `sh scripts/test_request_generator.sh` for the
generated-app binding and CLI safety tests.

## Generate form, query and URI requests

Select one explicit source per generated input adapter:

```sh
kranbelk make request Search --source query --fields 'term:string,limit:int'
kranbelk make request Draft --source form --fields 'title:string,count:int'
kranbelk make request Item --source uri --fields 'id:uint64'
```

The class and `input<ClassName>()` factory follow the same naming and scalar
schema as JSON. `--source json` is the default, so existing commands keep their
behavior. Each adapter rejects use with a different input source before reading
values. Bind it with the matching helper:

| Source | Reads | Route wrapper / direct binding |
| --- | --- | --- |
| `json` | JSON request body | `validatedJSONRequest` / `bindJSONStrict` |
| `query` | Decoded URL query values | `validatedQueryRequest` / `bindQuery` |
| `form` | URL-encoded body `PostForm`, without query fallback | `validatedFormRequest` / `bindForm` |
| `uri` | Registered route parameters, without query fallback | `validatedURIRequest` / `bindURI` |

For example, the generated URI request can bind an integer path parameter:

```km
import { Context, validatedURIRequest } from "kranbelk";
import { ItemRequest, inputItemRequest } from "./requests/item_request";

const show = validatedURIRequest<ItemRequest, bstring>(inputItemRequest(),
  (context: Context, input: ItemRequest): Result<bstring[]> => {
    if (input.id == 0) { return ok(["id_required"]); }
    return ok([]);
  },
  (context: Context, input: ItemRequest): Result<void> => {
    context.json(200, { id: input.id });
    return ok();
  })?;
app.getResult("/items/:id", show);
```

Query/form/URI keys match the generated camelCase names exactly. Additional
keys are ignored; this allows a form to contain a CSRF token alongside its DTO
fields. Repeated **declared** query/form fields are rejected, even for equal
values. Missing fields keep zero values; an explicitly empty numeric/bool value
fails conversion. Invalid escaping/text, numeric overflow, invalid booleans and
non-finite floats fail binding before rules. Boolean checkbox inputs should use
an explicit `value="true"` or `value="1"`. Unknown keys and duplicate-key behavior
in strict JSON remain governed by the JSON decoder as described above.

Generated form inputs support POST, PUT and PATCH with one valid
`application/x-www-form-urlencoded` Content-Type, including media parameters.
JSON, multipart and other form content types are rejected. Use a custom adapter
with the existing upload helpers for multipart forms. The reader checks normal
form parsing errors and selects `PostForm`; body limits must run before any
parsing middleware, which must also honor parsing errors.

Form binding does not configure authentication, CSRF or redirect/flash handling.
Install the relevant middleware before the route, then provide the existing
`validatedFormRequest` invalid-input and success callbacks. The generated reader
works after `csrfForm`, ignores its separate token field and cannot obtain a
missing body field from query parameters. See [the form workflow](FORMS.md).
Binding failures return the wrapper's existing `invalid_query`, `invalid_form`
or `invalid_uri` 400 response; application issues still follow the explicit
422/redirect callback. These source options do not add field constraints,
nullable/presence tracking or implicit ORM lookups.

## Author an input adapter

```km
import { Context, InputSource, RequestInput, createRequestInput, validatedJSONRequest } from "kranbelk";
import go binding from "github.com/gin-gonic/gin/binding";
import { Issue, newValidator } from "km-validate";

struct Registration { public Name: string; public Email: string; }
struct RawRegistration { public Name: bstring; public Email: bstring; }

const registrationInput = createRequestInput<RawRegistration, Registration>(
  (source: InputSource): Result<RawRegistration> => {
    let raw = RawRegistration { Name: b"", Email: b"" };
    const decoder = source.jsonDecoder()?;
    const err = decoder.Decode(&raw);
    if (err != nil) { return fail(err); }
    if (binding.Validator != nil) {
      const validation = binding.Validator.ValidateStruct(&raw);
      if (validation != nil) { return fail(validation); }
    }
    return ok(raw);
  },
  (raw: RawRegistration): Result<Registration> => {
    const Name = string(raw.Name)?;
    const Email = string(raw.Email)?;
    return ok(Registration { Name: Name, Email: Email });
  });

const register = validatedJSONRequest<Registration, Issue>(
  registrationInput,
  (context: Context, input: Registration): Result<Issue[]> => {
    const validator = newValidator();
    validator.required("name", input.Name)?;
    validator.email("email", input.Email)?;
    return ok(validator.all());
  },
  (context: Context, input: Registration): Result<void> => {
    context.json(201, { name: input.Name });
    return ok();
  })?;
app.postResult("/register", register);
```

The adapter reads into fresh raw DTO storage for each request. The framework
finishes strict JSON checks before invoking its checked constructor. Rules run before
the last callback. Only valid input reaches it. `validatedJSONRequest` uses
strict JSON binding: malformed input, unknown fields, and extra JSON values
return `400 {"error":"invalid_json"}`. Rule issues return Kranbelk's 422
`validation_failed` JSON response. A rule or database lookup error propagates
as a server error; the default handler returns a generic 500 without the
backend detail. The DTO is validated, not sanitized or filtered; normalize it
explicitly if needed.

`validatedQueryRequest` and `validatedURIRequest` apply the same flow to query
parameters and route parameters. Binding failures return `invalid_query` or
`invalid_uri` with status 400. `validatedFormRequest` binds form fields and
requires an `onInvalid(context, input, issues)` callback. Use it to store
safe old input and errors in a session flash value and redirect, or call
`context.validate(issues)` to return JSON 422. The callback must commit a
non-200 response or abort the request; otherwise Kranbelk returns a generic
500. Binding failures return `invalid_form` with status 400. See the
[form example](examples/forms/main.km) for POST/redirect/GET with one-shot
input restoration.
Validation rule callbacks can call the optional [message catalog](LOCALIZATION.md)
to translate issues for the request locale before returning them. The form
example uses it for English and Japanese errors and success notices.

Request authorization and CSRF remain application/group middleware. Register
those before the validated route. Rules may use a request-scoped repository or
service for `unique` and `exists`; there is no implicit ORM query or table
selection. Rule callbacks should use `context.requestContext()` for I/O and
return operational errors rather than converting them into input issues.

For a multipart upload, call `context.uploadBytes(field, maximumBytes)` inside
the rules callback and pass the result to `km-validate.file`. A missing file
returns `nil`; a present file returns at most `maximumBytes + 1` bytes, so the
validator can report `file_size` without buffering the whole file again.
The per-file limit is 0–32 MiB. Apply `limitBody` to the application or route
group **before** the upload route: multipart parsing happens before the file
read and needs its own total-request limit. The helper does not trust the
filename or declared Content-Type. File content checks remain the validator's
responsibility. See the [integration fixture](tests/fixtures/validated_request.km)
for a runnable multipart example.

`validatedUploadRequest` packages this sequence for one multipart file. It
binds the form, reads the file once per request, passes its bytes to the rules
callback, and passes the same bytes to the success handler only after all rules
pass. The handler can call `StorageStore.put` to save the validated content.
A file over the configured size limit gets a 413 response before custom rules;
application rules still decide whether a missing file or its content is valid.
Use `limitBody` ahead of the route to cap the entire multipart request.
For cookie-authenticated forms, install
[`csrfMultipart`](CSRF.md#multipart-upload-forms) after authentication and the
body limit, before form/upload validation. Its bounded token scan preserves the
body for these helpers and creates no temporary files before token validation.

The wrapper works with `Application` and `RouteGroup` `...Result` routes and
uses the same staged `RequestInput<T>` adapters as `bindJSON` and `bindForm`;
`Context.validate` still accepts application-owned issue arrays.
Those remain useful for custom response flows.

## Reader contracts and migration from pointer binding

Since Kinmokusei v0.4.10, `bindJSON`, `bindJSONStrict`, `bindQuery`, `bindURI`, and
`bindForm` take `RequestInput<T>` and return `Result<T>`. They no longer accept
an unconstrained writable `*T`. `validated*Request` helpers likewise take an
adapter as their first argument instead of a zero-argument DTO factory.

Define the adapter once per DTO and reuse it. `createRequestInput<Raw,T>` takes
a concrete reader and a checked constructor. Readers must allocate fresh raw
storage, including reference-bearing fields; construction must validate each
verified text field and build new native storage. An error produces no returned
native value. Only assign the successful result to an existing destination.
Callbacks retain ordinary side effects, so captured state is not rolled back.

`InputSource.kind()` distinguishes `json`, `query`, `uri`, and `form`:

- JSON readers use `source.jsonDecoder()`. Strict binding configures unknown-field
  rejection before reading and checks for `io.EOF` after one JSON value, before
  construction. Readers must not substitute a different decoder or ignore errors.
- Query/form readers can use `source.binder().Bind(source.request(), &raw)` at
  their concrete raw call site. This preserves Gin's configured binding and
  tag behavior; include concrete validation in the reader as appropriate.
- URI readers can use `binding.Uri.BindUri(source.uriValues(), &raw)`.

An adapter may support one format or branch on `kind()` to support several.
Readers retain responsibility for concrete raw validation/custom decoder policies;
the constructor receives only successful raw input after framework finishing.
See [the executable hello example](examples/hello/main.km),
[the validation fixture](tests/fixtures/validated_request.km), and
[the form example](examples/forms/main.km) for working adapters.
