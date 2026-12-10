# File storage

`StorageStore` is a callback contract for reading, writing, removing, and
building a public URL for a file. The first implementation is
`LocalStorageStore`, which confines access to an existing directory with Go's
`os.Root`. Register its adapter in application DI and close the owned local
store from a provider shutdown hook.

```km
import { createLocalStorageStore } from "kranbelk";
import go bytes from "bytes";
import go contextpkg from "context";
import go os from "os";

os.MkdirAll("./public/uploads", 0o700)?;
const local = createLocalStorageStore("./public/uploads", "/uploads")?;
const storage = local.adapter();
storage.put(contextpkg.Background(), "notes/hello.txt", bytes.NewBufferString("hello").Bytes())?;
const saved = storage.get(contextpkg.Background(), "notes/hello.txt")?;
const publicURL = storage.url("notes/hello.txt")?;
storage.remove(contextpkg.Background(), "notes/hello.txt")?;
local.close()?;
```

The directory must exist. To serve public files, register
`app.staticFiles("/uploads", "./public/uploads")` separately; `url` only builds
a root-relative path and does not expose files by itself. Pass an empty public
prefix for private storage; its `url` callback then returns an error. Mount only
a directory intended for public files; do not place private files or externally
managed symlinks in a publicly served directory. Storage
keys consist of slash-separated ASCII path segments beginning with a letter or
digit and containing letters, digits, dots, underscores, or hyphens. Keys are
limited to 512 bytes; absolute paths, dot segments, empty segments, backslashes,
query strings, fragments, and hidden dot-leading segments are rejected.

Reads distinguish a missing file from an existing empty file. Removal is
idempotent. Reads and writes are limited to 32 MiB; writes use a temporary file
in the target directory and rename it after a successful write. A canceled
context prevents an operation before it starts or commits, but local disk I/O
is not interrupted mid-call. The local store serializes its operations with
`close`, and operations after `close` fail. The storage contract can be
implemented by an application-specific remote backend.

For multipart uploads, apply `limitBody` before the route, then use
[`csrfMultipart`](CSRF.md#multipart-upload-forms) for cookie-authenticated forms
before parsing uploads. Keep the total-body limit even when submitting a CSRF
header. The CSRF scan does not save files or validate their content. Use
`validatedUploadRequest`. It binds the form, reads the named file once, passes
the same bytes to application-owned rules, and invokes the success handler only
when those rules pass. Call `storage.put(context.requestContext(), key, bytes)`
in that handler. Invalid fields or files never reach the write. A missing file
is `nil` and can be rejected with `km-validate.file`; a file over the configured
per-file limit receives `413 {"error":"upload_too_large"}` before custom rules.
Choose a storage key in the application; do not use a client-supplied filename
as the key without validating and normalizing it.
Binding failures return `400 invalid_form`, rule issues follow the supplied
invalid handler (usually 422 JSON or a form redirect), and storage failures
follow the normal Result error handler. The [km-validate integration fixture](tests/fixtures/validated_request.km)
exercises the complete request-to-storage flow. This API holds at most 32 MiB
per file in memory; streaming remains open work.

`createFakeStorageStore(publicPrefix)` provides an isolated in-memory
`StorageStore` for tests. It applies the same key, size, context, and public
prefix rules as the local implementation. Reads and writes copy bytes, so
mutating an input or returned slice cannot change a stored file. `failNext(error)`
injects one failure into the next valid operation, including URL generation,
without changing the stored data. Close the fake after the test; its adapter
then rejects operations. The fake does not simulate filesystem permissions,
symlinks, or atomic rename failures; use the local store tests for those cases.
