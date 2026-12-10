# Request locale and messages

`MessageCatalog` is an optional, application-owned catalog for translating
validation errors, form notices, and other view text. Add messages at startup;
registration and lookup are safe across concurrent requests. Applications
without localized views need no catalog.

```km
import { createMessageCatalog, validatedFormRequest } from "kranbelk";

const messages = createMessageCatalog("en")?;
messages.add("en", "validation.title", "Title is required")?;
messages.add("ja", "validation.title", "タイトルは必須です")?;
messages.addPlural("en", "draft.count", "{count} draft", "{count} drafts")?;
messages.addPlural("ja", "draft.count", "{count}件の下書き", "{count}件の下書き")?;

// In a validatedFormRequest rules callback:
const issue = messages.forRequest(context, "validation.title", 1, nil)?;
return ok([issue]);
```

`forRequest` selects a registered locale from `Accept-Language`, honoring
`q` weights and trying parent language tags (for example, `ja-JP` then `ja`).
Unsupported or malformed choices fall back to the configured default. Use
`locale(context)` to set the HTML `lang` attribute, or `translate(locale, …)`
when the application has already selected a locale. Missing keys fall back to
the default catalog and then return an error, so incomplete catalogs are
visible in tests. `{count}` is filled automatically; other named parameters
come from a string map. Values inserted into HTML views are escaped by
`html/template`, as with other view data.

`addPlural` provides `one` and `other` forms. English-style singular applies
to a count of one; French uses singular for zero and one; Japanese uses the
`other` form for all counts. Other locales currently use the English-style
rule. This is a small form-message interface, not a CLDR formatter for every
language or grammatical category. Applications needing more categories can
select a key explicitly and call `translate`.

The [form example](examples/forms/main.km) uses the catalog for invalid-input
messages and success notices, and checks English and Japanese POST/redirect/GET
flows. The request validator remains application-owned and optional; its
rules callback chooses message keys and passes the resulting issues to
`validatedFormRequest`.
