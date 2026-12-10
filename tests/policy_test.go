package kranbelk

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestPolicySetDeniesUnknownAbilityAndKeepsFailuresDistinct(t *testing.T) {
	policies := createPolicySet[*authUser]()
	request, _ := sessionContext("")
	user := &authUser{Name: "alice", Admin: false}
	allowed, err := policies.Allows(request, "notes.update", user)
	if err != nil || allowed {
		t.Fatalf("unknown ability: %v, %v", allowed, err)
	}
	if err := policies.Define("notes.update", func(_ *Context, principal *authUser) (bool, error) {
		return principal.Admin, nil
	}); err != nil {
		t.Fatal(err)
	}
	allowed, err = policies.Allows(request, "notes.update", user)
	if err != nil || allowed {
		t.Fatalf("reader authorized: %v, %v", allowed, err)
	}
	user.Admin = true
	allowed, err = policies.Allows(request, "notes.update", user)
	if err != nil || !allowed {
		t.Fatalf("administrator rejected: %v, %v", allowed, err)
	}
	backend := errors.New("policy database unavailable")
	if err := policies.Define("notes.delete", func(*Context, *authUser) (bool, error) { return false, backend }); err != nil {
		t.Fatal(err)
	}
	if _, err := policies.Allows(request, "notes.delete", user); !errors.Is(err, backend) {
		t.Fatalf("backend error lost: %v", err)
	}
	if err := policies.Define("notes.update", func(*Context, *authUser) (bool, error) { return true, nil }); err == nil {
		t.Fatal("duplicate policy replaced an existing rule")
	}
}

func TestPolicySetValidatesRegistrationAndRequest(t *testing.T) {
	policies := createPolicySet[string]()
	for _, ability := range []string{"", "bad ability", ".leading", strings.Repeat("a", 129)} {
		if err := policies.Define(ability, func(*Context, string) (bool, error) { return true, nil }); err == nil {
			t.Fatalf("invalid ability registered: %q", ability)
		}
	}
	if err := policies.Define("notes.read", nil); err == nil {
		t.Fatal("nil policy rule registered")
	}
	request, _ := sessionContext("")
	if _, err := policies.Allows(nil, "notes.read", "reader"); err == nil {
		t.Fatal("nil request accepted")
	}
	if _, err := policies.Allows(request, "bad ability", "reader"); err == nil {
		t.Fatal("invalid lookup accepted")
	}
	canceled, cancel := context.WithCancel(request.RequestContext())
	cancel()
	request.Native().Request = request.Native().Request.WithContext(canceled)
	if _, err := policies.Allows(request, "notes.read", "reader"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	request, _ = sessionContext("")
	if err := policies.Define("notes.read", func(ctx *Context, _ string) (bool, error) {
		stopped, stop := context.WithCancel(ctx.RequestContext())
		stop()
		ctx.Native().Request = ctx.Native().Request.WithContext(stopped)
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := policies.Allows(request, "notes.read", "reader"); !errors.Is(err, context.Canceled) {
		t.Fatalf("post-rule cancellation lost: %v", err)
	}
}

func TestPolicySetFeedsExistingAuthorizationMiddleware(t *testing.T) {
	policies := createPolicySet[*authUser]()
	if err := policies.Define("reports.view", func(_ *Context, user *authUser) (bool, error) { return user.Admin, nil }); err != nil {
		t.Fatal(err)
	}
	app := createApplication()
	private := app.Group("/reports")
	if err := testRouteGroupAuthenticate(private, authKey, authOptions, func(ctx *Context) (*authUser, error) {
		return &authUser{Name: "alice", Admin: ctx.Header("X-Role") == "admin"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := testRouteGroupAuthorizeAbility(private, authKey, authOptions, policies, "reports.view"); err != nil {
		t.Fatal(err)
	}
	private.Get("", func(ctx *Context) { ctx.Status(204) })
	if got := performRequest(app, "GET", "/reports", "", nil); got.Code != 403 {
		t.Fatalf("reader status=%d", got.Code)
	}
	if got := performRequest(app, "GET", "/reports", "", map[string]string{"X-Role": "admin"}); got.Code != 204 {
		t.Fatalf("admin status=%d", got.Code)
	}
	if err := testRouteGroupAuthorizeAbility(private, authKey, authOptions, policies, "bad ability"); err == nil {
		t.Fatal("invalid ability accepted")
	}
	if err := testRouteGroupAuthorizeAbility[*authUser](private, authKey, authOptions, nil, "reports.view"); err == nil {
		t.Fatal("nil policy set accepted")
	}
	unknown := app.Group("/unknown")
	if err := testRouteGroupAuthenticate(unknown, authKey, authOptions, func(*Context) (*authUser, error) { return &authUser{Admin: true}, nil }); err != nil {
		t.Fatal(err)
	}
	if err := testRouteGroupAuthorizeAbility(unknown, authKey, authOptions, policies, "reports.missing"); err != nil {
		t.Fatal(err)
	}
	unknown.Get("", func(*Context) { t.Fatal("unknown ability reached controller") })
	if got := performRequest(app, "GET", "/unknown", "", nil); got.Code != 403 {
		t.Fatalf("unknown ability status=%d", got.Code)
	}
}

func TestApplicationAuthorizeAbilityUsesSamePolicyContract(t *testing.T) {
	policies := createPolicySet[*authUser]()
	if err := policies.Define("account.view", func(_ *Context, user *authUser) (bool, error) { return user.Admin, nil }); err != nil {
		t.Fatal(err)
	}
	app := createApplication()
	if err := testApplicationAuthorizeAbility[*authUser](app, authKey, authOptions, nil, "account.view"); err == nil {
		t.Fatal("nil policy set accepted")
	}
	if err := testApplicationAuthorizeAbility(app, authKey, authOptions, policies, "bad ability"); err == nil {
		t.Fatal("invalid ability accepted")
	}
	if err := testApplicationAuthenticate(app, authKey, authOptions, func(ctx *Context) (*authUser, error) {
		return &authUser{Admin: ctx.Header("X-Role") == "admin"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := testApplicationAuthorizeAbility(app, authKey, authOptions, policies, "account.view"); err != nil {
		t.Fatal(err)
	}
	app.Get("/account", func(ctx *Context) { ctx.Status(204) })
	if got := performRequest(app, "GET", "/account", "", nil); got.Code != 403 {
		t.Fatalf("reader status=%d", got.Code)
	}
	if got := performRequest(app, "GET", "/account", "", map[string]string{"X-Role": "admin"}); got.Code != 204 {
		t.Fatalf("administrator status=%d", got.Code)
	}
}

func TestPolicySetConcurrentRegistrationAndChecks(t *testing.T) {
	policies := createPolicySet[string]()
	if err := policies.Define("reports.view", func(*Context, string) (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for index := 0; index < 8; index++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			request, _ := sessionContext("")
			if index%2 == 0 {
				if err := policies.Define("reports.extra"+string(rune('a'+index)), func(*Context, string) (bool, error) { return true, nil }); err != nil {
					t.Error(err)
				}
			} else {
				for attempt := 0; attempt < 100; attempt++ {
					allowed, err := policies.Allows(request, "reports.view", "reader")
					if err != nil || !allowed {
						t.Errorf("registered rule lost: %v, %v", allowed, err)
					}
				}
			}
		}(index)
	}
	workers.Wait()
}
