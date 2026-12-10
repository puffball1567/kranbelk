# Services and application lifecycle

Kranbelk provides explicit constructor injection through `Container`, typed
`ServiceKey<T>` values, and `ServiceProvider` hooks. It also supports constructing
controllers and services directly. There is no reflection-based constructor
selection, automatic scanning, or global service locator.

The container's term "service" covers any registered dependency, including a
repository, mail sender, business service, or an optional application use case.
It does not prescribe application layers or require one service per resource.
The [application architecture policy](DESIGN.md#アプリケーションの層と設計の自由度)
leaves controller granularity and Service / UseCase composition to the application;
there is no dedicated Action / UseCase runtime added by that policy.

The runnable [service example](examples/services/main.km) injects a singleton
`GreetingService` into a controller created for each request. Run it with
`keika run examples/services/main.km`, then request `/hello/Kinmokusei`.

## Unified scope registration

`Container.register<T>(key, ServiceRegistration<T>)` uses one `scope` field
for all four registration modes. The existing `singleton()` and `scoped()`
methods remain available.

| Scope | Contract |
| --- | --- |
| `Scope.DEFAULT` | Share one instance per registration in the container (singleton). |
| `Scope.REQUEST` | Share within one execution scope. HTTP middleware creates request scopes; jobs can explicitly use `scopeFor(context)`. |
| `Scope.TRANSIENT` | Give each consumer factory its own instance of each declared transient dependency. Repeated `get()` calls in that factory share it. Direct `get()` calls on an unrestricted resolver create fresh instances. |
| `Scope.INSTANCE` | Return the supplied, already-created value. Class and pointer identity is preserved; value types retain their normal copy semantics. |

```kinmokusei
container.register(greetingKey, ServiceRegistration<GreetingService> {
  scope: Scope.DEFAULT,
  dependencies: nil,
  factory: (services: ServiceResolver): Result<GreetingService> => {
    return ok(new GreetingService("Hello, "));
  },
  value: null,
})?;

container.register(existingKey, ServiceRegistration<GreetingService> {
  scope: Scope.INSTANCE,
  dependencies: nil,
  factory: null,
  value: serviceInstance(existingGreeting),
})?;
```

These snippets import `serviceInstance` from `kranbelk` and assume typed keys
and an existing `GreetingService` instance. Kinmokusei requires every struct
field. Factory registrations use `value: null`; INSTANCE registrations use
`value: serviceInstance(existingValue)`. The `ServiceInstance<T> | null` wrapper
distinguishes omission from a supplied scalar zero without constructing an
invalid empty `T`. Supplying any instance wrapper alongside a factory is rejected.
INSTANCE requires a wrapper containing a non-nil, type-compatible value, no factory
and no factory dependencies; `serviceInstance(0)` is a valid scalar instance. Invalid scope values and conflicting definitions fail before
registration changes the container.

The factory field has type `ServiceFactory<T> | null`. Use `null` for INSTANCE;
DEFAULT, REQUEST and TRANSIENT require a factory. Missing factories return a
Result error without reserving the key or invoking callbacks. The `singleton()`
and `scoped()` helpers enforce the same rule. Go callers can pass `nil` for an
absent factory. These checks preserve registration validation order.

Factories still declare dependencies explicitly. DEFAULT cannot depend on
REQUEST, including through TRANSIENT dependencies. A transient that needs a
request scope cannot be resolved from an unscoped resolver, and its factory
receives the consuming scope's context. A DEFAULT factory receives the
background context. No scope implicitly changes a consumer's lifetime.

Transient dependencies cache results, including failures, within one consumer
factory. Direct transient resolution does not cache successes or failures;
another explicit lookup can retry. Injected dependencies are not recreated on
each business-method call. Kernel warmup constructs DEFAULT and INSTANCE
registrations; it constructs transients only when needed by those factories.

Supplying an existing value does not transfer resource ownership or arrange
native `Close()` calls. Callers own any dependencies already captured by that
object. Automatic constructor discovery and class-only registration are not
implemented. See the runnable [four-scope example](examples/service-scopes/main.km).

## Registering services

```ts
const greetingKey = ServiceKey<GreetingService> { name: "greeting" };
const controllerKey = ServiceKey<GreetingController> { name: "greeting.controller" };
const container = new Container();

container.singleton<GreetingService>(greetingKey, nil,
  (services: ServiceResolver): Result<GreetingService> => {
    return ok(new GreetingService("Hello, "));
  })?;

container.scoped<GreetingController>(controllerKey, [greetingKey.name],
  (services: ServiceResolver): Result<GreetingController> => {
    const greeting = services.get(greetingKey)?;
    return ok(new GreetingController(greeting));
  })?;
```

The code runs inside a `Result` function and imports the types from `kranbelk`.
A key consists of a trimmed, nonempty name and an exact service type. Keys with
the same name and type refer to the same registration. Resolving a name through
a key with another type fails, even if the types implement a common interface;
register the desired interface type explicitly. Duplicate registrations fail.
Dependency names are copied during registration and cannot be blank or repeated.

`freeze()` validates missing dependencies, cycles, and singleton dependencies on
request-scoped services, including indirect dependencies. It freezes only a valid
container; a missing registration can be added after a validation failure.
`resolver()`, `scope()`, `scopeFor(context)`, and `warmup()` freeze automatically.
After freezing, registrations cannot change.

Factories resolve dependencies through their supplied resolver. An undeclared
dependency fails. Do not resolve through a captured container or another resolver
inside a factory: that bypasses the dependency contract and can deadlock recursive
construction. Factories and lifecycle hooks report failures with `Result`, and
must not panic. A factory that acquires resources before failing must release
those partial acquisitions itself or make them available to its provider's
shutdown hook.

## Lifetimes and request context

| API | Lifetime | Context |
| --- | --- | --- |
| `singleton(key, dependencies, factory)` | One cached value per container, shared across requests | Factory resolver uses `context.Background()` |
| `scoped(key, dependencies, factory)` | One cached value per scope | Factory resolver uses the scope's context |
| `resolver()` | Access to singleton services | `context.Background()` |
| `scope()` | New scope, including singleton access | `context.Background()` |
| `scopeFor(context)` | New scope, including singleton access | The supplied context |

Successful construction and `Result` failures are cached. Parallel resolution
constructs a singleton once and a scoped service once per scope. A factory
returning nil, including a typed nil, fails. A failed singleton is not retried;
a failed scoped service can be tried again in a new scope. DEFAULT and INSTANCE values
must support their intended concurrent use.

`ServiceResolver.context()` exposes the factory's context for database calls or
other cooperative work. Singleton construction intentionally does not capture a
request's values, cancellation, or deadline. Pass request context to a singleton's
business methods when handling a request.

`app.serviceScopes(container)` validates the graph and installs request middleware.
Install it once, before registering routes; a second installation fails. `Kernel.start()` installs it automatically
before provider boot hooks. A route can then resolve its controller:

```ts
app.getResult("/hello/:name", (context: Context): Result<void> => {
  const services = context.services()?;
  const controller = services.get(controllerKey)?;
  controller.show(context);
  return ok();
});
```

The middleware creates an independent scope using `Context.requestContext()` and
closes it when the handler chain returns, including errors and recovered panics.
An absent or invalid scope returns a `Result` error. `ServiceResolver.close()` is
idempotent and rejects further resolutions from the scope, including singleton
lookups. Resolutions already in progress may finish. Closing an unscoped resolver
does nothing; `Container.close()` rejects subsequent container access.

Scopes own the cache and its validity, not arbitrary service resources. Neither
scope closure nor container closure calls native `Close()` methods automatically.
Providers own application resources and release them in shutdown hooks. Request
code owns resources it acquires for a request and should use explicit cleanup.
Do not retain scoped services beyond a request or use them for background jobs.

## Providers and kernel

A `ServiceProvider` has a unique trimmed name and three optional callbacks:

- `register(container): Result<void>` registers factories and dependencies.
- `boot(app, services, startupContext): Result<void>` configures the application
  after all providers have prepared and all singletons have been constructed.
- `shutdown(cleanupContext): Result<void>` releases resources owned by the provider.

Use `null` for an absent `register`, `boot`, or `shutdown` hook. Generated
providers use these nullable hook contracts; update older explicit `nil` hooks
when adopting this source version.

Use `createKernel(app)`, `kernel.add(provider)`, and `kernel.services()` to compose
an application. Providers run in registration order. Shutdown runs in reverse
order. Register dependency providers before their dependants when their boot or
shutdown ordering matters. All registrations precede all preparations, which
precede singleton warmup and boot callbacks. `Kernel.addPrepared(provider,
prepare)` attaches an optional startup callback without changing the provider
struct. Ordinary `add(provider)` has no preparation. The
[SQL installer](DATABASE.md) uses it to open and ping a pool with the startup
context, then exposes that pool as a singleton.

`kernel.start(context, cleanupGrace)` validates the graph, eagerly constructs
singletons, installs request scopes, and boots providers before returning the
application. Scoped constructors remain lazy; startup validates their declared
graph, not their runtime factory behavior. Registration, preparation,
constructor, boot, or startup cancellation failures prevent HTTP serving.

Partial startup runs shutdown for every provider whose registration phase was
entered, including the provider that failed and registered providers whose boot
never ran. Shutdown hooks must tolerate partial initialization. Cleanup uses a
fresh background context with `cleanupGrace`, independent of a canceled startup
context. The returned error retains startup and cleanup failures with
`errors.Is` / `errors.As` support.

A kernel is used once. It cannot restart after startup failure or shutdown.
Adding providers after startup fails. Concurrent start/shutdown attempts do not
run hooks twice: calls during another lifecycle transition fail. Repeated shutdown
of a stopped kernel succeeds. The container is closed after provider cleanup.
Do not reuse an application partially modified by a failed boot.

Providers can use `kernel.lifetimeContext()` for background work that should
survive a short-lived startup context. It is canceled when startup fails or
shutdown begins. Join background work in the provider's shutdown hook before
releasing its dependencies.

## Serving and shutdown budget

`kernel.runUntil(context, runtimeOptions)` starts the kernel, creates the configured
HTTP server, and serves until cancellation or a server failure. `serveUntil(listener,
context, runtimeOptions)` accepts an existing listener. Once serving begins, the
server owns that listener; a caller remains responsible for a listener rejected
before serving starts. The server's address is unused with an existing listener.

On cancellation, the kernel:

1. Creates one background deadline using `RuntimeOptions.shutdownGrace`.
2. Cancels the kernel lifetime so owned streams and background tasks can stop.
3. Stops accepting connections and waits for active HTTP requests.
4. Forces HTTP connections closed if draining exceeds that deadline.
5. Runs provider shutdown hooks in reverse order using the remaining time.

Server startup failures also trigger provider cleanup. All shutdown hooks are
attempted even if an earlier hook fails or the budget has expired. Errors retain
both HTTP and provider failures. Hooks must observe the supplied context;
Kranbelk does not forcibly terminate a hook or a goroutine that ignores it.
Forced HTTP closure cannot guarantee that uncooperative handlers have returned.
WebSocket connections and background jobs require provider-owned cleanup.

For tests or non-HTTP programs, use `start()` followed by `shutdown(context)`.
Manual shutdown manages providers and does not stop a separately started HTTP
server; coordinate that server's drain before releasing its dependencies.

Generated applications use `app/providers.km` to install logging, HTTP-policy,
and route providers, and `app/main.km` uses the kernel for signal-driven serving. Route
listing and the HTTP smoke test still use explicit route registration without
starting application resources. Adapt those paths when routes require your
custom providers.

`kranbelk make service Billing` produces `BillingServiceKey` and
`provideBillingService()` with a singleton factory. Controller generation supplies
a typed key and a scoped provider factory. Generated registrations use `Scope.DEFAULT` for services and repositories and
`Scope.REQUEST` for controllers. Generated key and provider names include
the component kind and namespace, so `Admin/User` and `Public/User` can coexist. Add these providers to
`configureProviders()` to enable their bindings; factories are not registered
automatically. Update the declared dependencies and constructor call together
when adding injection, following the runnable example. Direct `new Controller(...)`
and existing route registration remain supported.

## Authenticated principals

Request-scoped factories can use `principalFromContext<T>(services.context(), key)`
after authentication. Kernel-installed scopes see principals published by later
provider-installed authentication through a synchronized request-specific carrier.
Singletons cannot obtain request identities. Resolve identity-dependent services
after authentication; an earlier factory failure remains cached. The middleware,
error, key-type, and lifetime contracts are in
[AUTHENTICATION.md](AUTHENTICATION.md).


## Scope lifetime cancellation

`ServiceResolver.context()` preserves the context originally supplied to
`scopeFor`. `lifetimeContext()` retains its values/deadline and is additionally
canceled when the resolver closes. Resources that must stop at scope completion
use the latter; generated database Execution services do so. Root resolvers
return `context.Background()` for both methods. Closing a resolver remains
idempotent and does not cancel its caller-owned parent context.
