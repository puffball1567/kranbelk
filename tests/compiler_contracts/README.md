# Kinmokusei interoperability checks

Run `KEIKA=keika sh scripts/check_compiler_contracts.sh` from the repository.
These probes are independent of the framework source, and do not replace the
existing validation suite. They test the supported v0.4.10 replacements without
importing Kranbelk, and verify that the unsafe legacy calls remain rejected.

Verified locally with the official Kinmokusei v0.4.10 compiler on 2026-10-25:

| Probe | Result | Framework requirement | Upstream tracking |
| --- | --- | --- | --- |
| `raw_text` | Passes checking and execution | Explicit raw/verified text conversion | — |
| `native_box` | Passes checking and execution | Native generic downcasts reject `Box<bstring>` as `Box<string>` | [#140](https://github.com/puffball1567/kinmokusei/issues/140) |
| `safe_generic_json` | Passes checking and execution | `jsonSnapshot` handles generic native records, indentation, and unsupported-value errors | [#138](https://github.com/puffball1567/kinmokusei/issues/138) |
| `safe_generic_observations` | Passes checking and execution | `inspectNil` handles typed nil pointers/interfaces/slices; direct generic `fmt.Sprintf` works | [#138](https://github.com/puffball1567/kinmokusei/issues/138) |
| `staged_input` | Passes checking and execution | `bindInput` preserves the destination after partial decoding or invalid UTF-8 and publishes once on success | [#141](https://github.com/puffball1567/kinmokusei/issues/141) |

The three original generic probes are now **negative controls**:

| Probe | Required rejection |
| --- | --- |
| `generic_json` | Direct `encoding/json.Marshal(T)` cannot erase arbitrary native contracts to Go `any` |
| `generic_binding` | Direct `encoding/json.Unmarshal(..., *T)` cannot write arbitrary native storage |
| `generic_nil` | Direct `reflect.ValueOf(T)` cannot expose reflective capabilities |

The script requires the expected diagnostics as well as successful runtime
execution of the positive probes. A passing script means these compiler
contracts work; it does **not** mean the unchanged Kranbelk API is compatible.
The standard framework suite now validates the migrated implementation separately.

Kranbelk now uses the new APIs: snapshots return text-only errors rather than
the original error identity/unwrap chain, observations replace reflective nil
inspection, and input needs concrete fresh raw readers plus checked native
constructors. Generic writes into `*T` remain prohibited. DI/event storage uses native contract-aware boxes instead of arbitrary reflection
extraction. The native-box probe remains a regression test; native framework
fixtures additionally test cross-contract service/event keys and HTTP adapters.
The framework minimum compiler is v0.4.10; CI uses v0.4.12. Public generic Go
projections intentionally have no native source proof; tests enter concrete
Kinmokusei factories rather than inventing proof tokens.

The upstream contracts are documented in
[safe generic adapters](https://github.com/puffball1567/kinmokusei/blob/v0.4.10/website/guide/safe-go-adapters.md)
and [staged input](https://github.com/puffball1567/kinmokusei/blob/v0.4.10/website/guide/input-adapters.md).
