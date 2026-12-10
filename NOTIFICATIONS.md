# Mail and notifications

For private password-reset delivery, [PasswordResetMailer](AUTHENTICATION.md#private-reset-mail-delivery)
uses the same transport with credential-pinned, application-confirmed destinations, a fixed HTTPS
form URL and a separate token line in the text body. It neither accepts a
request-supplied destination nor installs a public issuance endpoint. Tests use
fake delivery and isolated loopback STARTTLS; no external message is sent. The
notes example provides [optional SMTP configuration](examples/notes/README.md#configure-private-reset-mail)
with startup validation and a shutdown-aware private delivery service. Contact
enrollment is separately opt-in; anonymous reset issuance/privacy controls and
owner-change notices remain application-owned.

`RecoveryAddressMailer` separately sends a confirmation proof to a proposed
recovery mailbox. It keeps a fixed HTTPS form URL and a body-only token, but
publishes no active address; confirmation requires an independently authorized
current account version and atomic store replacement. Notes checks password/MFA
at both steps through its [private confirmation service](examples/notes/README.md#confirm-a-new-recovery-address).
Notes can separately expose [authenticated JSON enrollment](examples/notes/README.md#authenticated-address-enrollment-api)
and [HTML enrollment](examples/notes/README.md#html-recovery-address-enrollment)
through the configured SMTP service and shared mail budgets; it adds no anonymous
reset sender or automatic mail job.

`MailTransport` and `NotificationChannel` are callback-based adapter contracts.
`sendMail` and `sendNotification` validate inputs, respect cancellation, and pass
independent message snapshots to adapters. A `Notification` has a recipient,
title, and body. A channel decides how those fields are delivered.

```km
const mail = createFakeMailTransport();
defer mail.close();
const channel = mailNotificationChannel(mail.adapter(), "sender@example.test")?;
sendNotification(channel, contextpkg.Background(),
  new Notification("alice@example.test", "Report ready", "Your report is ready."))?;
const sent = mail.messages();
```

Delivery inputs explicitly allow `null` so validation can return a `Result`
error before transport invocation, SMTP dialing, channel selection or job
construction. This applies to `sendMail`, `sendNotification`, dispatcher sends,
`notificationDeliveryJob` and the standard adapters' `send` callbacks. Custom
`MailTransport.send` callbacks take `MailMessage | null`; custom
`NotificationChannel.send` callbacks take `Notification | null`. Check missing
values before reading fields when implementing an adapter. The helper functions
still validate and snapshot messages before invoking a custom callback.
`htmlMailNotificationChannel` rejects a missing template during construction;
notification job registration rejects a missing worker or dispatcher.
Rejected input does not freeze channel registration, consume a fake's injected
failure, or append to fake history. Fake matchers may be `null` for explicit
configuration rejection; an invoked matcher always receives a required snapshot.

`FakeMailTransport` and `FakeNotificationChannel` also provide
`assertSent(matcher, expected)` and `assertNothingSent()`, returning
`Result<void>`. Matchers receive independent snapshots and can check recipients,
body, subject/title, or attachment metadata. Mismatches report counts without
recorded content. See [feature testing](TESTING.md) for lifecycle/concurrency
rules and an executable HTTP-to-worker example.

`mailNotificationChannel` maps the notification recipient, title, and body to
one text `MailMessage` and uses the supplied mail transport. A mail message
requires a sender, 1–100 recipient addresses, a nonempty subject of at most
512 bytes, and text of at most 1 MiB. Addresses are parsed as single RFC 5322
mailboxes. Line breaks in addresses or subjects are rejected. The generic
notification contract allows recipients that are not email addresses; the mail
channel applies email validation when sending.

`NotificationDispatcher` registers channels under names during application
startup. `send(name, context, notification)` selects one; `sendVia(names,
context, notification)` selects 1–16 distinct channels in the given order.
It validates every name before sending, so an unknown name cannot cause a
partial delivery. Delivery stops at the first channel error; channels that
already succeeded are not rolled back. Registration freezes after the first
valid send. `close()` rejects new sends, while an in-progress send may finish
using its selected channel snapshot.

`NotificationTemplate` substitutes `{{name}}` placeholders from a string map:

```km
const dispatcher = createNotificationDispatcher();
defer dispatcher.close();
const mailChannel = mailNotificationChannel(mail.adapter(), "sender@example.test")?;
dispatcher.register("mail", mailChannel)?;
const template = createNotificationTemplate("Report {{id}} ready", "Your report {{id}} is ready.")?;
let values = makeMap[bstring, bstring]();
values["id"] = "42";
dispatcher.send("mail", contextpkg.Background(),
  template.render("alice@example.test", values)?)?;
```

Only ASCII letter, digit, and underscore variable names are supported, and a
name must begin with a letter. Missing values and malformed delimiters fail
explicitly. Data values are inserted as text and are not parsed again. Title
and body source limits are 8 KiB and 64 KiB; rendering checks the 512-byte
title and 1 MiB body limits before each append. This is a text template, not
an HTML template or a general-purpose expression language. Template sources
belong to trusted application code. The same compiled template can render
concurrently.

To deliver after a SQL commit, create a `notificationDeliveryJob` from the
rendered notification and selected channel names, stage it with
`SQLAfterCommitEvents.enqueueJob`, and register its worker handler with
`registerNotificationJobHandler`. The worker supplies an independent context.
See [QUEUE.md](QUEUE.md) and the SQLite example in
`examples/notification_jobs/main.km.in` for the complete flow. Delivery remains
at most once with the current in-memory queue.

For SMTP submission, create a transport with the server host and port, optional
username and password, an end-to-end timeout, and optional trusted roots. Pass
`nil` roots to use the system trust store:

```km
const smtp = createSMTPMailTransport("smtp.example.com", 587, username, password,
  10 * time.Second, nil)?;
sendMail(smtp.adapter(), workerContext,
  new MailMessage("sender@example.com", ["alice@example.com"], "Report ready", "Ready."))?;
```

The SMTP adapter requires advertised STARTTLS and a verified TLS connection
(TLS 1.2 or newer) before authentication or mail submission. It supports
optional SMTP PLAIN authentication after TLS. Port 465 implicit TLS is not
supported. The timeout covers the whole connection and exchange; canceling
the context closes the connection. The adapter encodes non-ASCII subjects and
quoted-printable UTF-8 text, normalizes body line endings, and sends one
message per connection. A successful call means the SMTP server accepted the
message, not that it reached the recipient's inbox. If a connection ends after
the DATA command, the server may have accepted the message even when the call
returns an error; retry only with application-level duplicate handling.

`FakeMailTransport` and `FakeNotificationChannel` record successful sends in
memory. `messages()` and `notifications()` return independent snapshots.
`failNext(error)` injects one failure on the next valid send. Closing a fake
clears its history and rejects later sends. Both fakes are safe for concurrent
calls. Run `keika run examples/notifications/main.km` for a working example.

An application can also supply its own `MailTransport` or another
`NotificationChannel`. Send from a worker-owned context when delivery happens
after an HTTP request. For durable staging and retry after a database commit,
use the optional SQLite outbox described below; the in-memory queue retains its
acknowledged crash gap. The optional HTML channel below renders the same
notification data into mail with a text alternative.

## HTML mail with a text alternative

```kinmokusei
const message = createHTMLMailMessage(
  "sender@example.test", ["alice@example.test"], "Report ready",
  "Your report is ready.",
  "<p>Your <strong>report</strong> is ready.</p>",
)?;
sendMail(transport, workerContext, message)?;
```

`createHTMLMailMessage(sender, to, subject, text, htmlBody)` returns the existing
`MailMessage` type and snapshots the recipient list. `htmlBody` is an optional
public field; the existing four-argument `new MailMessage(...)` constructor sets
it to an empty string and continues to produce text-only mail. The factory
requires a nonempty HTML body. When HTML is present, both bodies must contain
valid UTF-8 and non-whitespace content. Each body is limited to 1 MiB, independently.
The existing sender, 1–100 recipient and subject/header rules still apply.
`sendMail` and both built-in transports validate again, so mutating the message
cannot bypass those checks.

Without attachments, the SMTP adapter emits `multipart/alternative` with the text part first and HTML
last, following the representation order in
[RFC 2046 section 5.1.4](https://www.rfc-editor.org/rfc/rfc2046#section-5.1.4).
Each part declares UTF-8 and uses quoted-printable transfer encoding. A fresh
standard-library MIME boundary is generated for every send. Body line endings
are normalized independently; body content cannot supply MIME headers or choose
the boundary. The outer message has no part-specific transfer encoding. Mail
without HTML or attachments keeps the existing single `text/plain` encoding. STARTTLS, verified
certificates, authentication ordering, cancellation, whole-exchange deadlines and
error/ambiguous-delivery behavior are unchanged for both representations.

HTML is supplied as already-rendered application content. This API does not
parse templates, sanitize markup or derive a text version from HTML. Escape user
data with a context-aware template renderer before building HTML, keep template
sources trusted, and supply a useful text alternative. `NotificationTemplate`
remains a text renderer; its substitutions do not provide HTML escaping.
Receiving clients control
HTML rendering and may block styles, images or links. A dedicated escaping template API and bounded attachment API are described
below. Inline images remain separate work.

`sendMail`, `FakeMailTransport.send`, and `messages()` preserve independent
snapshots of both bodies and recipients. Fake failures do not add a message to
history. Application-owned transports receive `htmlBody` and must support it or
return an explicit error rather than silently discard it. The built-in
`mailNotificationChannel` produces plain text. Use `htmlMailNotificationChannel`
below to render the existing notification data into HTML mail. The versioned
notification-job payload and queue/outbox size limits remain unchanged.

The [notification example](examples/notifications/main.km) records text and HTML
mail without an external delivery. Core tests parse generated MIME and actual
TLS SMTP traffic, compare both decoded alternatives, check header injection,
body/encoding limits, fresh boundaries and concurrent fake snapshots, and cut
output at every byte to ensure partial MIME writes return an error. No live mail
service is needed.

## HTML mail templates

```kinmokusei
const greeting = createHTMLMailTemplate(
  "Hello {{name}}",
  "Hello {{name}}. View {{url}}",
  "<p>Hello <strong>{{name}}</strong></p><a href=\"{{url}}\">View report</a>",
)?;
let values = makeMap[bstring, bstring]();
values["name"] = "Alice <script>";
values["url"] = "https://example.test/report?a=1&b=2";
const message = greeting.render("sender@example.test", ["alice@example.test"], values)?;
sendMail(transport, workerContext, message)?;
```

`HTMLMailTemplate.render(sender, to, values)` returns the existing `MailMessage`.
Subject and text use literal substitutions; HTML values are escaped according
to their HTML/attribute/URL/JavaScript/CSS context by the standard
[`html/template` engine](https://pkg.go.dev/html/template).
For example, `<script>` in the name becomes `&lt;script&gt;` in HTML and remains
ordinary text in the text alternative. The `&` in the link becomes `&amp;`.
An unsafe dynamic URL may become the engine's inert `#ZgotmplZ` marker rather
than an error; validate application URL policy separately when rejection is
required. Static template markup is trusted application code, not sanitized input.

All three sources use the same `{{name}}` placeholders. Names start with an ASCII
letter and contain only letters, digits and underscores, up to 128 bytes.
There are at most 128 distinct variables across the three sources. Functions,
loops, conditions, includes, dotted expressions and raw-HTML values are not
exposed by this API. Names such as `html` are ordinary data keys, not escape
bypasses. Inserted values are never parsed as a new template. Literal closing
`}}` in HTML remains valid, so nested CSS braces work; existing text-only
`NotificationTemplate` parsing behavior is unchanged.

| Bound | Limit |
| --- | --- |
| Subject source | Nonempty UTF-8, at most 8 KiB |
| Text / HTML source | Each nonempty UTF-8, at most 64 KiB |
| Value map | At most 128 valid-name entries; total key plus UTF-8 value bytes at most 1 MiB |
| Rendered subject | Existing 512-byte/header rules |
| Text / unescaped HTML expansion | Each at most 1 MiB |
| Escaped HTML output | At most 1 MiB |

Every map entry, including unused entries, counts toward input limits and is
validated. Missing referenced values are errors, including HTML-only values;
constant templates need no values. Maps are snapshotted per render. Callers must
not mutate maps or recipient lists while rendering reads them. A compiled
template can render concurrently with independent snapshots. The output message
has independent recipient/body values and passes ordinary mail validation.

HTML expansion is checked before escaping to bound repeated processing even
when a filter shrinks values. Escaped output is read through a limit plus one
byte; overflow closes the pipe and joins the producer before returning an error.
This bounds received output, not every temporary allocation inside the escaper.
Invalid HTML contexts and over-limit rendering return no partial message, and
native rendering diagnostics are not returned with submitted values or markup.
The method does not send mail itself. HTTP/request cancellation is checked by
`sendMail`; local template rendering has no request-context parameter.

HTML template source must belong to trusted application code. The restricted
placeholder language reduces exposed features; it is not a sandbox for user-
authored templates or a general HTML sanitizer. Do not use it to parse arbitrary
HTML submitted by clients. The notification-job payload is unchanged; the HTML
notification channel renders it using the worker's configured template.

### Supported template runtimes

Build with a patched stable Go release: at least Go 1.26.11 on the 1.26 branch,
or Go 1.27.4 on newer supported release branches. Prerelease/development/custom
version strings are refused. The supported floors are intentionally conservative
and include known contextual-escaping fixes such as
[GO-2026-6599](https://pkg.go.dev/vuln/GO-2026-6599) and
[GO-2026-6600](https://pkg.go.dev/vuln/GO-2026-6600).
Use current security patches; these floors are not a claim about future issues.
The module/manifest language level remains 1.25 for source compatibility.

The runtime check is applied at HTML mail template construction/rendering and
existing `ViewSet.addParsed` registration (also used by `addPage`). Unsupported
runtimes fail before template execution. Plain notification templates and raw
HTML mail construction do not invoke the HTML template engine. CI now builds
with the patched 1.26 release branch and the latest stable release. A separate
fixture compiles/runs on Go 1.25 to verify refusal, not to support production
rendering on that version.

```sh
KRANBELK_HTML_RUNTIME_EXPECT=allow sh scripts/test_html_template_runtime.sh
```

Use `KRANBELK_HTML_RUNTIME_EXPECT=deny` only with an intentionally unsupported
Go binary on `PATH` to test the guard. Select the patched toolchain on `PATH`
when running the compiler; Go's module language version does not select or
establish a secure renderer by itself.

## HTML notification channel

Configure a trusted template alongside the transport during worker startup:

```km
const layout = createHTMLMailTemplate(
  "{{title}}", "{{body}}",
  "<article><h1>{{title}}</h1><p>{{body}}</p><small>{{recipient}}</small></article>"
)?;
const channel = htmlMailNotificationChannel(transport, "sender@example.test", layout)?;
dispatcher.register("mail", channel)?;
```

`htmlMailNotificationChannel(transport, sender, template)` returns the same
`NotificationChannel` used by direct dispatch, `registerNotificationJobHandler`
and `deliverNotificationJob`. It supplies exactly three named values: `title`,
`body` and `recipient`. Missing template values fail before transport execution.
The configured sender and notification recipient determine the mail envelope;
template output cannot change either address. Use verified contact data or
trusted recipient configuration.

Producers continue to create `notificationDeliveryJob(["mail"], notification)`
and enqueue or stage it as usual. The existing version-1 envelope contains the
notification data and channel names, without HTML or a template. The consumer's
configuration determines the rendered layout, so changing the template can also
change pending/retried messages. Keep versioned channel names and their matching
worker configuration when a job must retain a particular layout.

The channel validates the notification and checks cancellation before rendering,
then passes the worker context to `sendMail`. Rendering and transport errors are
returned to the caller. SQLiteOutbox retains its retry state on failure and
acknowledges only successful delivery; it remains at least once and does not
deduplicate SMTP sends. The in-process queue retains its existing failure and
durability semantics. Canceling the producer's HTTP context after commit does
not cancel a worker that uses its own context.

Template input/output, header and mail-body limits still apply. For example, an
empty notification body rendered as the whole text alternative fails, and the
combined template-value budget includes all three field names and values. Queue
and Outbox payloads still have their 64 KiB limit. No attachments are added by
this channel. Use an application-owned channel for additional fields or files.

The runnable SQLite [queue example](examples/notification_jobs/main.km.in) and
[Outbox example](examples/outbox/main.km.in) render HTML through a fake transport
without network delivery. They verify commit/rollback and escaped HTML; the
Outbox example also closes and reopens the database before delivery.

## Mail attachments

```kinmokusei
// reportBytes is a byte[] obtained from an application-owned report/storage service.
const report = createMailAttachment("report.csv", "text/csv", reportBytes)?;
const message = greeting.render("sender@example.test", ["alice@example.test"], values)?;
message.attach(report)?;
sendMail(transport, workerContext, message)?;
```

`createMailAttachment(name, contentType, contents)` creates an immutable attachment.
The constructor snapshots the supplied bytes; `bytes()` returns a new copy.
`name()`, `contentType()` and `size()` expose metadata. The MIME type is stored in
lowercase. An attachment can be shared between independent messages; its payload
has no public mutation API. `MailMessage.attach(attachment)` validates a candidate
message before adding it. An error leaves the prior attachment list intact.
The existing four-argument MailMessage constructor starts with no attachments.
Both plain and template-rendered HTML messages accept the same attachment type.

| Bound | Limit |
| --- | --- |
| Attachments per message | At most 10 |
| File bytes | At most 5 MiB per attachment; empty files are valid |
| Combined file bytes | At most 10 MiB, separate from body limits |
| Filename | Nonempty UTF-8 basename of at most 255 bytes |
| MIME type | Concrete ASCII `type/subtype` of at most 127 bytes; no parameters |

Names may contain Unicode, spaces and punctuation such as semicolons. Path
separators, colons, `.`/`..`, surrounding whitespace, C0/C1 controls and DEL are
rejected. Case-insensitive duplicate names in a message are refused. Filenames
are labels for MIME metadata, not storage paths. The MIME type uses alphanumeric
initial characters and ordinary registered-name punctuation (`!#$&^_.+-`).
Wildcards, malformed types and composite `multipart/*`/`message/*` types are not
supported by this base64 attachment encoder. Use a discrete type such as
`application/pdf`, `text/csv` or `application/octet-stream`. It does not infer a
type from the filename or verify that bytes match the declared type.

Attachment bytes are opaque: there is no character conversion or newline
normalization. The API never reads a local filename, fetches a URL or extracts an
archive. Applications explicitly load authorized content and choose appropriate
filename/type/content policies. Upload validation, malware scanning and receiving
client behavior remain application/deployment concerns. This API is not a file
scanner or a guarantee that an attached document is safe to open.

The SMTP adapter emits outer
[`multipart/mixed`](https://www.rfc-editor.org/rfc/rfc2046.html#section-5.1.3).
Its first part is either the text body or a nested `multipart/alternative`
containing text then HTML. Attachment parts follow in supplied order, with
`Content-Disposition: attachment`, a safely formatted filename parameter, and
base64 transfer encoding. Filenames use the standard
[`mime.FormatMediaType`](https://pkg.go.dev/mime#FormatMediaType) formatter;
Unicode names are encoded as MIME parameters. Base64 lines are at most 76
characters and end in CRLF, following
[RFC 2045 section 6.8](https://www.rfc-editor.org/rfc/rfc2045.html#section-6.8).
Multipart containers use distinct fresh boundaries and have no body transfer
encoding of their own. No inline disposition or Content-ID/image API is added.

`sendMail`, `FakeMailTransport.send` and `SMTPMailTransport.send` validate
attachments before calling a transport or dialing SMTP. Direct changes to the
public `attachments` slice cannot skip count/size/metadata checks. Copies preserve
an independent slice of immutable attachments; changing an input or returned byte
slice cannot alter stored payloads or fake history. Treat MailMessage as a mutable
per-operation builder: do not modify a message or its lists concurrently while
it is being attached/sent. Sharing an immutable attachment across independent
messages is supported. Fake send failures do not append history.

The mutable `attachments` field has type `MailAttachmentInput[]`, where
`MailAttachmentInput` is `MailAttachment | null`. Direct assignment of a missing
element is rejected during send validation. `attach(null)` returns an error and
preserves the existing list. Declare separately built input lists with this alias;
required-element arrays and nullable-element arrays are distinct source types.
When inspecting a list, bind an element and check `null` before accessing it.

The wire encoder writes base64 in bounded chunks rather than building the whole
encoded attachment. It obtains one byte snapshot per file while encoding; this
is an in-memory, bounded attachment API rather than streaming storage. MIME adds
size overhead, so raw limits do not guarantee acceptance by a provider's total
message limit. Existing SMTP TLS/authentication/deadline/cancellation and ambiguous
acceptance behavior remain the same. An application-owned transport must support
attachments or return an explicit error rather than report success after dropping
them.

The notification-job envelope contains notification data, without files. The
standard HTML channel adds no attachments. Queue and outbox payload limits do
not increase; build attachments in an application-owned channel/worker from
small authorized job data or a stable storage reference. A durable outbox may
repeat a delivery after an acknowledgment failure; attaching a file does not add
destination-side deduplication.

The [notification example](examples/notifications/main.km) records a CSV attachment
on a rendered HTML message using the fake transport. Core tests parse both mixed
structures and actual verified-TLS SMTP traffic, compare binary/empty payloads and
Unicode filenames, exercise base64 chunk boundaries, exact size/count limits,
metadata refusal, history snapshots and concurrent sends, and fail output at every
byte to verify error propagation. No external delivery is performed.

## Durable staging

[SQLiteJobOutbox](OUTBOX.md) stores notification jobs atomically with an application's
business writes. A worker can call `deliverNotificationJob(context, dispatcher,
payload)` to use the same bounded decoder and named-channel dispatch as the
ordinary notification worker. Lease expiry, retries and acknowledgment failure
can cause duplicates; standard mail channels do not automatically deduplicate
by the outbox's stable ID. Trusted recipient configuration/verified contact data
and the application's storage/privacy policy still apply. The [outbox example](examples/outbox/main.km.in)
checks rollback, database reopen, fake-channel delivery and template-rendered HTML mail.
