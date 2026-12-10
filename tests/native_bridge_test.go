package kranbelk

import (
	"context"
	"io"
	"net/http"
	"reflect"

	"github.com/gin-gonic/gin"
	support "github.com/puffball1567/kranbelk/tests/native_support"
)

type diService = support.DIService
type authUser = support.AuthUser
type eventRecord = support.EventRecord

var nativeTestOps = map[reflect.Type]any{
	reflect.TypeFor[any]():          testAnyOps(),
	reflect.TypeFor[string]():       testStringOps(),
	reflect.TypeFor[int]():          testIntOps(),
	reflect.TypeFor[*diService]():   testServiceOps(),
	reflect.TypeFor[*authUser]():    testUserOps(),
	reflect.TypeFor[eventRecord]():  testEventOps(),
	reflect.TypeFor[*eventRecord](): testEventPointerOps(),
	reflect.TypeFor[*SQLDatabase](): testDatabaseOps(),
	reflect.TypeFor[*Session]():     testSessionOps(),
	reflect.TypeFor[io.Closer]():    testCloserOps(),
}

func nativeOps[T any]() TestTypeOps[T] { return nativeTestOps[reflect.TypeFor[T]()].(TestTypeOps[T]) }
func testContainerSingleton[T any](c *Container, k ServiceKey[T], deps []string, f func(*ServiceResolver) (T, error)) error {
	return nativeOps[T]().Singleton(c, k, deps, f)
}
func testContainerScoped[T any](c *Container, k ServiceKey[T], deps []string, f func(*ServiceResolver) (T, error)) error {
	return nativeOps[T]().Scoped(c, k, deps, f)
}
func testContainerRegister[T any](c *Container, k ServiceKey[T], d ServiceRegistration[T]) error {
	return nativeOps[T]().Register(c, k, d)
}
func testContainerResolve[T any](c *Container, k ServiceKey[T], scope *ServiceScope, path []string) (*StoredValue, error) {
	return nativeOps[T]().Resolve(c, k, scope, path)
}
func testServiceResolverGet[T any](r *ServiceResolver, k ServiceKey[T]) (T, error) {
	return nativeOps[T]().Get(r, k)
}
func testserviceValue[T any](v *StoredValue) (T, error) { return nativeOps[T]().Unpack(v) }
func testApplicationAuthenticate[T any](a *Application, k PrincipalKey[T], o AuthenticationOptions, f func(*Context) (T, error)) error {
	return nativeOps[T]().AppAuthenticate(a, k, o, f)
}
func testRouteGroupAuthenticate[T any](a *RouteGroup, k PrincipalKey[T], o AuthenticationOptions, f func(*Context) (T, error)) error {
	return nativeOps[T]().GroupAuthenticate(a, k, o, f)
}
func testApplicationAuthorize[T any](a *Application, k PrincipalKey[T], o AuthenticationOptions, f func(*Context, T) (bool, error)) error {
	return nativeOps[T]().AppAuthorize(a, k, o, f)
}
func testRouteGroupAuthorize[T any](a *RouteGroup, k PrincipalKey[T], o AuthenticationOptions, f func(*Context, T) (bool, error)) error {
	return nativeOps[T]().GroupAuthorize(a, k, o, f)
}
func testApplicationAuthorizeAbility[T any](a *Application, k PrincipalKey[T], o AuthenticationOptions, p *PolicySet[T], ability string) error {
	return nativeOps[T]().AppAbility(a, k, o, p, ability)
}
func testRouteGroupAuthorizeAbility[T any](a *RouteGroup, k PrincipalKey[T], o AuthenticationOptions, p *PolicySet[T], ability string) error {
	return nativeOps[T]().GroupAbility(a, k, o, p, ability)
}
func testContextPrincipal[T any](c *Context, k PrincipalKey[T]) (T, error) {
	return nativeOps[T]().Principal(c, k)
}
func testClientActingAs[T any](c *TestClient, k PrincipalKey[T], v T) (*TestClient, error) {
	return nativeOps[T]().ActingAs(c, k, v)
}
func testAuthenticator[T any](k PrincipalKey[T]) (func(*Context) (T, error), error) {
	return nativeOps[T]().TestAuthenticator(k)
}
func testprincipalFromContext[T any](c context.Context, k PrincipalKey[T]) (T, error) {
	if c == nil {
		return principalFromContext[T](nil, k)
	}
	return nativeOps[T]().Principal(NewContext(&gin.Context{Request: (&http.Request{}).WithContext(c)}), k)
}
func testEventDispatcherOn[T any](d *EventDispatcher, k EventKey[T], f func(context.Context, T) error) error {
	return nativeOps[T]().On(d, k, f)
}
func testEventDispatcherDispatch[T any](d *EventDispatcher, c context.Context, k EventKey[T], v T) error {
	return nativeOps[T]().Dispatch(d, c, k, v)
}
func testFakeEventDispatcherWatch[T any](d *FakeEventDispatcher, k EventKey[T]) error {
	return nativeOps[T]().Watch(d, k)
}
func testFakeEventDispatcherReceived[T any](d *FakeEventDispatcher, k EventKey[T]) ([]T, error) {
	return nativeOps[T]().Received(d, k)
}
func testFakeEventDispatcherFailNext[T any](d *FakeEventDispatcher, k EventKey[T], e error) error {
	return nativeOps[T]().FailNext(d, k, e)
}
func testSQLAfterCommitEventsDispatch[T any](s *SQLAfterCommitEvents, d *EventDispatcher, k EventKey[T], v T) error {
	return nativeOps[T]().AfterCommit(s, d, k, v)
}
