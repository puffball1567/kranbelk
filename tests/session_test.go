package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var sessionLife = SessionLifetime{IdleTimeout: 10 * time.Second, AbsoluteTimeout: 25 * time.Second}

func sessionContext(cookie string) (*Context, *httptest.ResponseRecorder) {
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Request = httptest.NewRequest("POST", "/", nil)
	if cookie != "" {
		c.Request.Header.Set("Cookie", cookie)
	}
	return NewContext(c), r
}
func memorySessions(t *testing.T, capacity int) *MemorySessionStore {
	t.Helper()
	s, e := createMemorySessionStore(capacity)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func sessionManager(t *testing.T, s SessionStore) *SessionManager {
	t.Helper()
	m, e := createSessionManager(defaultSessionOptions(), s)
	if e != nil {
		t.Fatal(e)
	}
	return m
}

func TestMemorySessionLifecycleAndAbsoluteExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	s := memorySessions(t, 2)
	s.clock = func() time.Time { return now }
	ctx := context.Background()
	original, e := s.Create(ctx, "", sessionLife)
	if e != nil {
		t.Fatal(e)
	}
	if original.Subject() != "" || !original.Created().Equal(now) || !original.Expires().Equal(now.Add(10*time.Second)) || !original.AbsoluteExpires().Equal(now.Add(25*time.Second)) || original.Id() == original.CsrfToken() {
		t.Fatal("invalid snapshot")
	}
	now = now.Add(9 * time.Second)
	loaded, e := s.Load(ctx, original.Id())
	if e != nil || !loaded.Expires().Equal(now.Add(10*time.Second)) {
		t.Fatal(loaded, e)
	}
	if !original.Expires().Equal(time.Unix(1010, 0)) {
		t.Fatal("snapshot mutated")
	}
	now = now.Add(9 * time.Second)
	rotated, e := s.Rotate(ctx, original.Id(), "account/one")
	if e != nil {
		t.Fatal(e)
	}
	if rotated.Id() == original.Id() || rotated.CsrfToken() == original.CsrfToken() || rotated.Subject() != "account/one" || !rotated.Created().Equal(original.Created()) || !rotated.AbsoluteExpires().Equal(original.AbsoluteExpires()) || !rotated.Expires().Equal(original.AbsoluteExpires()) {
		t.Fatal("invalid rotation")
	}
	if _, e = s.Load(ctx, original.Id()); !errors.Is(e, authenticationRequired()) {
		t.Fatal("old ID survived", e)
	}
	now = now.Add(6 * time.Second)
	if _, e = s.Load(ctx, rotated.Id()); e != nil {
		t.Fatal(e)
	}
	now = now.Add(time.Second)
	if _, e = s.Load(ctx, rotated.Id()); !errors.Is(e, authenticationRequired()) {
		t.Fatal("absolute expiry extended", e)
	}
	if _, e = s.Rotate(ctx, rotated.Id(), "account/one"); !errors.Is(e, authenticationRequired()) {
		t.Fatal(e)
	}
	if e = s.Revoke(ctx, rotated.Id()); e != nil {
		t.Fatal(e)
	}
	fresh, e := s.Create(ctx, "account/two", sessionLife)
	if e != nil {
		t.Fatal(e)
	}
	s.Revoke(ctx, fresh.Id())
	s.Revoke(ctx, fresh.Id())
	if _, e = s.Load(ctx, fresh.Id()); !errors.Is(e, authenticationRequired()) {
		t.Fatal(e)
	}
}

func TestMemorySessionFlashLifecycleAndLimits(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1000, 0)
	s := memorySessions(t, 2)
	s.clock = func() time.Time { return now }
	first, e := s.Create(ctx, "", sessionLife)
	if e != nil {
		t.Fatal(e)
	}
	second, e := s.Create(ctx, "", sessionLife)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.PutFlash(ctx, first.Id(), "notice", "<saved>"); e != nil {
		t.Fatal(e)
	}
	if e = s.PutFlash(ctx, first.Id(), "empty", ""); e != nil {
		t.Fatal(e)
	}
	value, e := s.TakeFlash(ctx, second.Id(), "notice")
	if e != nil || value.Found {
		t.Fatal("flash crossed sessions", value, e)
	}
	value, e = s.TakeFlash(ctx, first.Id(), "empty")
	if e != nil || !value.Found || value.Value != "" {
		t.Fatal("empty flash lost", value, e)
	}
	rotated, e := s.Rotate(ctx, first.Id(), "user")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.TakeFlash(ctx, first.Id(), "notice"); !errors.Is(e, authenticationRequired()) {
		t.Fatal("old ID read flash", e)
	}
	value, e = s.TakeFlash(ctx, rotated.Id(), "notice")
	if e != nil || !value.Found || value.Value != "<saved>" {
		t.Fatal("rotation lost flash", value, e)
	}
	value, e = s.TakeFlash(ctx, rotated.Id(), "notice")
	if e != nil || value.Found {
		t.Fatal("flash was read twice", value, e)
	}
	for i := 0; i < 32; i++ {
		if e = s.PutFlash(ctx, rotated.Id(), fmt.Sprint(i), "v"); e != nil {
			t.Fatal(e)
		}
	}
	requireError(t, s.PutFlash(ctx, rotated.Id(), "overflow", "v"), "capacity")
	if e = s.PutFlash(ctx, rotated.Id(), "0", "updated"); e != nil {
		t.Fatal("overwrite used extra capacity", e)
	}
	value, e = s.TakeFlash(ctx, rotated.Id(), "0")
	if e != nil || value.Value != "updated" || !value.Found {
		t.Fatal(value, e)
	}
	if e = s.PutFlash(ctx, rotated.Id(), "new", "v"); e != nil {
		t.Fatal("take did not release capacity", e)
	}
	if e = s.Revoke(ctx, rotated.Id()); e != nil {
		t.Fatal(e)
	}
	if _, e = s.TakeFlash(ctx, rotated.Id(), "new"); !errors.Is(e, authenticationRequired()) {
		t.Fatal("revoked flash readable", e)
	}
	if e = s.PutFlash(ctx, rotated.Id(), "new", "v"); !errors.Is(e, authenticationRequired()) {
		t.Fatal("revoked flash writable", e)
	}
	if e = s.PutFlash(ctx, second.Id(), "notice", "expires"); e != nil {
		t.Fatal(e)
	}
	now = now.Add(10 * time.Second)
	if _, e = s.TakeFlash(ctx, second.Id(), "notice"); !errors.Is(e, authenticationRequired()) {
		t.Fatal("expired flash readable", e)
	}
}

func TestMemorySessionAttributesPersistAcrossReadsAndRotation(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1000, 0)
	s := memorySessions(t, 2)
	s.clock = func() time.Time { return now }
	first, e := s.Create(ctx, "", sessionLife)
	if e != nil {
		t.Fatal(e)
	}
	other, e := s.Create(ctx, "", sessionLife)
	if e != nil {
		t.Fatal(e)
	}
	attributes := s.AttributeAdapter()
	if e = attributes.Put(ctx, first.Id(), "theme", "dark"); e != nil {
		t.Fatal(e)
	}
	if e = attributes.Put(ctx, first.Id(), "empty", ""); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		read, err := attributes.Get(ctx, first.Id(), "theme")
		if err != nil || !read.Found() || read.Value() != "dark" {
			t.Fatal("attribute was consumed", read, err)
		}
	}
	read, e := attributes.Get(ctx, other.Id(), "theme")
	if e != nil || read.Found() {
		t.Fatal("attribute crossed sessions", read, e)
	}
	read, e = attributes.Get(ctx, first.Id(), "empty")
	if e != nil || !read.Found() || read.Value() != "" {
		t.Fatal("empty attribute lost", read, e)
	}
	rotated, e := s.Rotate(ctx, first.Id(), "user")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = attributes.Get(ctx, first.Id(), "theme"); !errors.Is(e, authenticationRequired()) {
		t.Fatal("old ID read attribute", e)
	}
	read, e = attributes.Get(ctx, rotated.Id(), "theme")
	if e != nil || !read.Found() || read.Value() != "dark" {
		t.Fatal("rotation lost attribute", read, e)
	}
	if e = attributes.Remove(ctx, rotated.Id(), "theme"); e != nil {
		t.Fatal(e)
	}
	if e = attributes.Remove(ctx, rotated.Id(), "theme"); e != nil {
		t.Fatal("remove was not idempotent", e)
	}
	read, e = attributes.Get(ctx, rotated.Id(), "theme")
	if e != nil || read.Found() {
		t.Fatal("removed attribute survived", read, e)
	}
	for i := 0; i < 31; i++ {
		if e = attributes.Put(ctx, rotated.Id(), fmt.Sprint(i), "v"); e != nil {
			t.Fatal(e)
		}
	}
	requireError(t, attributes.Put(ctx, rotated.Id(), "overflow", "v"), "capacity")
	if e = attributes.Put(ctx, rotated.Id(), "0", "updated"); e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"", " padded", strings.Repeat("x", 129)} {
		requireError(t, attributes.Put(ctx, rotated.Id(), key, "x"), "key")
		_, e = attributes.Get(ctx, rotated.Id(), key)
		requireError(t, e, "key")
		requireError(t, attributes.Remove(ctx, rotated.Id(), key), "key")
	}
	requireError(t, attributes.Put(ctx, rotated.Id(), "valid", strings.Repeat("x", 16385)), "value")
	for _, action := range []func(context.Context, string) error{
		func(c context.Context, id string) error { return attributes.Put(c, id, "test", "value") },
		func(c context.Context, id string) error { _, err := attributes.Get(c, id, "test"); return err },
		func(c context.Context, id string) error { return attributes.Remove(c, id, "test") },
	} {
		requireError(t, action(nil, rotated.Id()), "context")
		if err := action(ctx, "bad"); !errors.Is(err, authenticationRequired()) {
			t.Fatal(err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if err := action(canceled, rotated.Id()); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	if e = s.Revoke(ctx, rotated.Id()); e != nil {
		t.Fatal(e)
	}
	if _, e = attributes.Get(ctx, rotated.Id(), "empty"); !errors.Is(e, authenticationRequired()) {
		t.Fatal("revoked attribute survived", e)
	}
	now = now.Add(11 * time.Second)
	if _, e = attributes.Get(ctx, other.Id(), "theme"); !errors.Is(e, authenticationRequired()) {
		t.Fatal("expired attribute survived", e)
	}
	if _, e = attributes.Get(ctx, "bad", "theme"); !errors.Is(e, authenticationRequired()) {
		t.Fatal(e)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = attributes.Get(canceled, other.Id(), "theme"); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	s.Close()
	if _, e = attributes.Get(ctx, other.Id(), "theme"); e == nil || !strings.Contains(e.Error(), "closed") {
		t.Fatal(e)
	}
	requireError(t, attributes.Put(ctx, other.Id(), "theme", "light"), "closed")
	requireError(t, attributes.Remove(ctx, other.Id(), "theme"), "closed")
}

func TestMemorySessionFlashValidationCancellationAndConcurrentTake(t *testing.T) {
	ctx := context.Background()
	s := memorySessions(t, 2)
	v, e := s.Create(ctx, "", sessionLife)
	if e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"", " padded", "padded ", strings.Repeat("k", 129)} {
		requireError(t, s.PutFlash(ctx, v.Id(), key, "v"), "key")
		_, e = s.TakeFlash(ctx, v.Id(), key)
		requireError(t, e, "key")
	}
	requireError(t, s.PutFlash(ctx, v.Id(), "valid", strings.Repeat("v", 16385)), "value")
	for _, id := range []string{"", "bad"} {
		if e = s.PutFlash(ctx, id, "notice", "v"); !errors.Is(e, authenticationRequired()) {
			t.Fatal(e)
		}
		if _, e = s.TakeFlash(ctx, id, "notice"); !errors.Is(e, authenticationRequired()) {
			t.Fatal(e)
		}
	}
	for _, action := range []func(context.Context) error{
		func(c context.Context) error { return s.PutFlash(c, v.Id(), "notice", "v") },
		func(c context.Context) error { _, e := s.TakeFlash(c, v.Id(), "notice"); return e },
	} {
		requireError(t, action(nil), "context")
		c, cancel := context.WithCancel(ctx)
		cancel()
		if e = action(c); !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
		waitingCtx, cancel := context.WithCancel(ctx)
		waiting := &rateWaitingContext{Context: waitingCtx, entered: make(chan struct{})}
		done := make(chan error, 1)
		s.mutex.Lock()
		go func() { done <- action(waiting) }()
		<-waiting.entered
		cancel()
		s.mutex.Unlock()
		if e = <-done; !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
	}
	if e = s.PutFlash(ctx, v.Id(), "notice", "once"); e != nil {
		t.Fatal(e)
	}
	var wins atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, e := s.TakeFlash(ctx, v.Id(), "notice")
			if e != nil {
				t.Error(e)
			} else if value.Found {
				if value.Value != "once" {
					t.Error(value)
				}
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal("flash had multiple readers", wins.Load())
	}
	s.Close()
	requireError(t, s.PutFlash(ctx, v.Id(), "notice", "v"), "closed")
	_, e = s.TakeFlash(ctx, v.Id(), "notice")
	requireError(t, e, "closed")
}

func TestMemorySessionCapacityValidationAndCancellation(t *testing.T) {
	for _, n := range []int{0, -1} {
		_, e := createMemorySessionStore(n)
		requireError(t, e, "capacity")
	}
	ctx := context.Background()
	s := memorySessions(t, 2)
	now := time.Unix(1000, 0)
	s.clock = func() time.Time { return now }
	first, _ := s.Create(ctx, "a", sessionLife)
	life := sessionLife
	life.IdleTimeout = 20 * time.Second
	second, _ := s.Create(ctx, "b", life)
	_, e := s.Create(ctx, "c", sessionLife)
	requireError(t, e, "capacity exhausted")
	now = now.Add(10 * time.Second)
	third, e := s.Create(ctx, "c", sessionLife)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Load(ctx, first.Id()); !errors.Is(e, authenticationRequired()) {
		t.Fatal("idle expiry", e)
	}
	if _, e = s.Load(ctx, second.Id()); e != nil {
		t.Fatal("live entry evicted", e)
	}
	_, e = s.Create(ctx, "d", sessionLife)
	requireError(t, e, "capacity exhausted")
	if _, e = s.Rotate(ctx, third.Id(), "changed"); e != nil {
		t.Fatal("rotation needs extra capacity", e)
	}
	for _, l := range []SessionLifetime{{}, {IdleTimeout: -1, AbsoluteTimeout: time.Second}, {IdleTimeout: 2 * time.Second, AbsoluteTimeout: time.Second}} {
		_, e = s.Create(ctx, "a", l)
		requireError(t, e, "timeouts")
	}
	for _, subject := range []string{" padded", "padded ", strings.Repeat("x", 513)} {
		_, e = s.Create(ctx, subject, sessionLife)
		requireError(t, e, "subject")
		_, e = s.Rotate(ctx, second.Id(), subject)
		requireError(t, e, "subject")
	}
	for _, id := range []string{"", "short", strings.Repeat("!", 52), strings.Repeat("a", 129)} {
		_, e = s.Load(ctx, id)
		if !errors.Is(e, authenticationRequired()) {
			t.Fatal(e)
		}
		_, e = s.Rotate(ctx, id, "a")
		if !errors.Is(e, authenticationRequired()) {
			t.Fatal(e)
		}
		if e = s.Revoke(ctx, id); !errors.Is(e, authenticationRequired()) {
			t.Fatal(e)
		}
	}
	for _, action := range []func(context.Context) error{func(c context.Context) error { _, e := s.Create(c, "a", sessionLife); return e }, func(c context.Context) error { _, e := s.Load(c, second.Id()); return e }, func(c context.Context) error { _, e := s.Rotate(c, second.Id(), "a"); return e }, func(c context.Context) error { return s.Revoke(c, second.Id()) }} {
		requireError(t, action(nil), "context")
		c, cancel := context.WithCancel(ctx)
		cancel()
		if e := action(c); !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
	}
	waitingCtx, cancel := context.WithCancel(ctx)
	waiting := &rateWaitingContext{Context: waitingCtx, entered: make(chan struct{})}
	done := make(chan error, 1)
	s.mutex.Lock()
	go func() { _, e := s.Load(waiting, second.Id()); done <- e }()
	<-waiting.entered
	cancel()
	s.mutex.Unlock()
	if e := <-done; !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	s.Close()
	s.Close()
	_, e = s.Create(ctx, "a", sessionLife)
	requireError(t, e, "closed")
	_, e = s.Load(ctx, second.Id())
	requireError(t, e, "closed")
	_, e = s.Rotate(ctx, second.Id(), "a")
	requireError(t, e, "closed")
	requireError(t, s.Revoke(ctx, second.Id()), "closed")
	_, e = NewMemorySessionStore(0).Create(ctx, "", sessionLife)
	requireError(t, e, "capacity")
}

func TestMemorySessionGenerationFailuresAndConcurrentRotation(t *testing.T) {
	s := memorySessions(t, 128)
	ctx := context.Background()
	old, _ := s.Create(ctx, "account", SessionLifetime{IdleTimeout: time.Hour, AbsoluteTimeout: 2 * time.Hour})
	originalGenerator := s.generate
	s.generate = func() string { return old.Id() }
	_, e := s.Create(ctx, "a", sessionLife)
	requireError(t, e, "generation")
	_, e = s.Rotate(ctx, old.Id(), "a")
	requireError(t, e, "generation")
	if _, e = s.Load(ctx, old.Id()); e != nil {
		t.Fatal("collision destroyed old ID", e)
	}
	s.generate = func() string { return "bad" }
	_, e = s.Create(ctx, "a", sessionLife)
	requireError(t, e, "generation")
	s.generate = originalGenerator
	var wins, misses atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := s.Rotate(ctx, old.Id(), "account")
			if e == nil {
				wins.Add(1)
				if v.Id() == old.Id() || v.CsrfToken() == old.CsrfToken() {
					t.Error("unchanged rotation")
				}
			} else if errors.Is(e, authenticationRequired()) {
				misses.Add(1)
			} else {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 || misses.Load() != 63 {
		t.Fatal(wins.Load(), misses.Load())
	}
	var created atomic.Int64
	for i := 0; i < 128; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, e := s.Create(ctx, fmt.Sprint(i), sessionLife)
			if e == nil {
				created.Add(1)
			} else if !strings.Contains(e.Error(), "capacity") {
				t.Error(e)
			}
		}(i)
	}
	wg.Wait()
	if created.Load() != 127 {
		t.Fatal(created.Load())
	}
}

func TestSessionManagerCookiesAnonymousRotationAndLogout(t *testing.T) {
	s := memorySessions(t, 4)
	m := sessionManager(t, s.Adapter())
	c, r := sessionContext("")
	anonymous, e := m.Start(c, "")
	if e != nil {
		t.Fatal(e)
	}
	cookies := r.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal(cookies)
	}
	cookie := cookies[0]
	if cookie.Name != "__Host-kranbelk_session" || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Domain != "" || cookie.Path != "/" || cookie.MaxAge < 28799 || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(cookie, r.Header())
	}
	c, r = sessionContext(cookie.Name + "=" + anonymous.Id())
	if _, e = m.Authenticate(c); !errors.Is(e, authenticationRequired()) {
		t.Fatal("anonymous authenticated", e)
	}
	if len(r.Result().Cookies()) != 0 {
		t.Fatal("read refreshed Cookie ID")
	}
	c, r = sessionContext(cookie.Name + "=" + anonymous.Id())
	rotated, e := m.Rotate(c, "account/one")
	if e != nil {
		t.Fatal(e)
	}
	if rotated.Id() == anonymous.Id() || rotated.CsrfToken() == anonymous.CsrfToken() {
		t.Fatal("fixation")
	}
	c, _ = sessionContext(cookie.Name + "=" + anonymous.Id())
	if _, e = m.Current(c); !errors.Is(e, authenticationRequired()) {
		t.Fatal(e)
	}
	c, r = sessionContext(cookie.Name + "=" + rotated.Id())
	authenticated, e := m.Authenticate(c)
	if e != nil || authenticated.Subject() != "account/one" || len(r.Result().Cookies()) != 0 {
		t.Fatal(authenticated, e)
	}
	// Only the last session cookie survives; unrelated response cookies are retained.
	c, r = sessionContext(cookie.Name + "=" + rotated.Id())
	c.Native().Writer.Header().Add("Set-Cookie", "other=value; Path=/")
	c.Native().Writer.Header().Add("Set-Cookie", cookie.Name+"=obsolete; Path=/")
	if e = m.Logout(c); e != nil {
		t.Fatal(e)
	}
	cookies = r.Result().Cookies()
	if len(cookies) != 2 || cookies[0].Name != "other" || cookies[1].MaxAge != -1 || cookies[1].Value != "" || !cookies[1].HttpOnly || !cookies[1].Secure || cookies[1].SameSite != http.SameSiteLaxMode {
		t.Fatal(cookies)
	}
	c, _ = sessionContext(cookie.Name + "=" + rotated.Id())
	if _, e = m.Current(c); !errors.Is(e, authenticationRequired()) {
		t.Fatal("revoked session loaded", e)
	}
	c, r = sessionContext("")
	if e = m.Logout(c); e != nil || len(r.Result().Cookies()) != 1 {
		t.Fatal(e)
	}
}

func TestSessionConfigurationSnapshotsCookieModesAndLimits(t *testing.T) {
	s := memorySessions(t, 32)
	for _, mode := range []string{"lax", "strict", "none"} {
		o := defaultSessionOptions()
		o.SameSite = mode
		m, e := createSessionManager(o, s.Adapter())
		if e != nil {
			t.Fatal(e)
		}
		o.Secure = false
		o.CookieName = "mutated"
		c, r := sessionContext("")
		v, e := m.Start(c, "a")
		if e != nil {
			t.Fatal(e)
		}
		cookie := r.Result().Cookies()[0]
		want := http.SameSiteLaxMode
		if mode == "strict" {
			want = http.SameSiteStrictMode
		}
		if mode == "none" {
			want = http.SameSiteNoneMode
		}
		if !cookie.Secure || cookie.SameSite != want || cookie.Name != defaultSessionOptions().CookieName {
			t.Fatal(cookie)
		}
		c, r = sessionContext(cookie.Name + "=" + v.Id())
		m.Logout(c)
		if r.Result().Cookies()[0].SameSite != want {
			t.Fatal("deletion policy changed")
		}
	}
	for _, mutate := range []func(*SessionOptions){func(o *SessionOptions) { o.CookieName = "" }, func(o *SessionOptions) { o.CookieName = "bad name" }, func(o *SessionOptions) { o.SameSite = "default" }, func(o *SessionOptions) { o.Secure = false }, func(o *SessionOptions) { o.CookieName = "__Secure-test"; o.Secure = false }, func(o *SessionOptions) { o.CookieName = "__Http-test"; o.Secure = false }, func(o *SessionOptions) { o.CookieName = "plain"; o.Secure = false; o.SameSite = "none" }, func(o *SessionOptions) { o.Lifetime.IdleTimeout = 0 }} {
		o := defaultSessionOptions()
		mutate(&o)
		if _, e := createSessionManager(o, s.Adapter()); e == nil {
			t.Fatal("invalid options", o)
		}
	}
	for _, field := range []string{"create", "load", "rotate", "revoke"} {
		calls := 0
		adapter := SessionStore{
			Create: func(context.Context, string, SessionLifetime) (*Session, error) { calls++; return nil, nil },
			Load:   func(context.Context, string) (*Session, error) { calls++; return nil, nil },
			Rotate: func(context.Context, string, string) (*Session, error) { calls++; return nil, nil },
			Revoke: func(context.Context, string) error { calls++; return nil },
		}
		switch field {
		case "create":
			adapter.Create = nil
		case "load":
			adapter.Load = nil
		case "rotate":
			adapter.Rotate = nil
		case "revoke":
			adapter.Revoke = nil
		}
		_, e := createSessionManager(defaultSessionOptions(), adapter)
		requireError(t, e, "callbacks")
		if calls != 0 {
			t.Fatal("invalid session configuration invoked a callback", field, calls)
		}
	}
	bad := NewSessionManager(SessionOptions{}, s.Adapter())
	c, _ := sessionContext("")
	_, e := bad.Start(c, "")
	requireError(t, e, "timeouts")
	bad = NewSessionManager(defaultSessionOptions(), SessionStore{})
	_, e = bad.Start(c, "")
	requireError(t, e, "callbacks")
	o := defaultSessionOptions()
	o.CookieName = "plain"
	o.Secure = false
	m, e := createSessionManager(o, s.Adapter())
	if e != nil {
		t.Fatal(e)
	}
	c, r := sessionContext("")
	_, e = m.Start(c, "")
	if e != nil || r.Result().Cookies()[0].Secure {
		t.Fatal(e)
	}
}

func TestSessionCookieLookupAndCommittedCancellation(t *testing.T) {
	s := memorySessions(t, 4)
	m := sessionManager(t, s.Adapter())
	v, _ := s.Create(context.Background(), "a", defaultSessionOptions().Lifetime)
	name := defaultSessionOptions().CookieName
	for _, raw := range []string{"", name + "=bad", name + "=" + v.Id() + "; " + name + "=" + v.Id(), name + "=" + strings.Repeat("a", 52)} {
		c, r := sessionContext(raw)
		_, e := m.Current(c)
		if !errors.Is(e, authenticationRequired()) || len(r.Result().Cookies()) != 0 {
			t.Fatal(raw, e)
		}
		if e = m.Logout(c); e != nil {
			t.Fatal(e)
		}
	}
	// Cancellation and committed/aborted responses never reach adapters.
	adapter := SessionStore{Create: func(context.Context, string, SessionLifetime) (*Session, error) {
		t.Fatal("create called")
		return nil, nil
	}, Load: func(context.Context, string) (*Session, error) { t.Fatal("load called"); return nil, nil }, Rotate: func(context.Context, string, string) (*Session, error) { t.Fatal("rotate called"); return nil, nil }, Revoke: func(context.Context, string) error { t.Fatal("revoke called"); return nil }}
	m = sessionManager(t, adapter)
	var e error
	for _, kind := range []string{"nil", "written", "aborted", "canceled"} {
		c, _ := sessionContext(name + "=" + v.Id())
		switch kind {
		case "nil":
			c = nil
		case "written":
			c.Text(202, "kept")
		case "aborted":
			c.Abort()
		case "canceled":
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			c.Native().Request = c.Native().Request.WithContext(ctx)
		}
		if _, e = m.Start(c, "a"); e == nil {
			t.Fatal(kind)
		}
		if _, e = m.Current(c); e == nil {
			t.Fatal(kind)
		}
		if _, e = m.Rotate(c, "a"); e == nil {
			t.Fatal(kind)
		}
		if e = m.Logout(c); e == nil {
			t.Fatal(kind)
		}
	}
}

func TestSessionAdapterFailuresAndInvalidSnapshots(t *testing.T) {
	now := time.Now()
	old := NewSession(createCSRFToken(), "a", createCSRFToken(), now, now.Add(time.Minute), now.Add(time.Hour))
	newSession := func() *Session {
		return NewSession(createCSRFToken(), "a", createCSRFToken(), now, now.Add(time.Minute), old.AbsoluteExpires())
	}
	base := SessionStore{Create: func(context.Context, string, SessionLifetime) (*Session, error) { return newSession(), nil }, Load: func(context.Context, string) (*Session, error) { return old, nil }, Rotate: func(context.Context, string, string) (*Session, error) { return newSession(), nil }, Revoke: func(context.Context, string) error { return nil }}
	for _, kind := range []string{"nil", "id", "token", "subject", "future-created", "expired", "absolute-before", "far-future", "equal-secrets", "wrong-create-subject", "wrong-load-id", "same-rotation-id", "same-rotation-token", "rotation-subject", "rotation-created", "rotation-absolute"} {
		v := newSession()
		switch kind {
		case "nil":
			v = nil
		case "id":
			v.identifier = "bad"
		case "token":
			v.token = "bad"
		case "subject":
			v.account = " padded"
		case "future-created":
			v.started = now.Add(time.Hour)
		case "expired":
			v.expiry = now.Add(-time.Hour)
		case "absolute-before":
			v.absoluteExpiry = now
		case "far-future":
			v.absoluteExpiry = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
		case "equal-secrets":
			v.token = v.identifier
		case "wrong-create-subject", "rotation-subject":
			v.account = "other"
		case "same-rotation-id":
			v.identifier = old.Id()
		case "same-rotation-token":
			v.token = old.CsrfToken()
		case "rotation-created":
			v.started = now.Add(-time.Hour)
		case "rotation-absolute":
			v.absoluteExpiry = now.Add(2 * time.Hour)
		}
		adapter := base
		adapter.Create = func(context.Context, string, SessionLifetime) (*Session, error) { return v, nil }
		adapter.Rotate = func(context.Context, string, string) (*Session, error) { return v, nil }
		if kind == "wrong-load-id" {
			adapter.Load = func(context.Context, string) (*Session, error) { return v, nil }
		}
		m := sessionManager(t, adapter)
		c, r := sessionContext(defaultSessionOptions().CookieName + "=" + old.Id())
		var e error
		if strings.Contains(kind, "rotation") {
			_, e = m.Rotate(c, "a")
		} else if kind == "wrong-load-id" {
			_, e = m.Current(c)
		} else {
			_, e = m.Start(c, "a")
		}
		if e == nil || len(r.Result().Cookies()) != 0 {
			t.Fatal(kind, e, r.Header())
		}
	}
	for _, action := range []string{"create", "load", "rotate", "revoke"} {
		adapter := base
		failure := errors.New("backend failure")
		switch action {
		case "create":
			adapter.Create = func(context.Context, string, SessionLifetime) (*Session, error) { return nil, failure }
		case "load":
			adapter.Load = func(context.Context, string) (*Session, error) { return nil, failure }
		case "rotate":
			adapter.Rotate = func(context.Context, string, string) (*Session, error) { return nil, failure }
		case "revoke":
			adapter.Revoke = func(context.Context, string) error { return failure }
		}
		m := sessionManager(t, adapter)
		c, r := sessionContext(defaultSessionOptions().CookieName + "=" + old.Id())
		var e error
		switch action {
		case "create":
			_, e = m.Start(c, "a")
		case "load":
			_, e = m.Current(c)
		case "rotate":
			_, e = m.Rotate(c, "a")
		case "revoke":
			e = m.Logout(c)
		}
		if !errors.Is(e, failure) || len(r.Result().Cookies()) != 0 {
			t.Fatal(action, e, r.Header())
		}
	}
	for _, subject := range []string{" padded", strings.Repeat("x", 513)} {
		m := sessionManager(t, base)
		c, _ := sessionContext(defaultSessionOptions().CookieName + "=" + old.Id())
		_, e := m.Start(c, subject)
		requireError(t, e, "subject")
		_, e = m.Rotate(c, subject)
		requireError(t, e, "subject")
	}
	// Delay rounding and portable Max-Age bounds, independent of the server idle deadline.
	for _, duration := range []time.Duration{time.Second, time.Second + 1, time.Duration(1<<63 - 1)} {
		m := sessionManager(t, base)
		m.clock = func() time.Time { return now }
		v := newSession()
		v.absoluteExpiry = now.Add(duration)
		v.expiry = v.absoluteExpiry
		c, r := sessionContext("")
		adapter := base
		adapter.Create = func(context.Context, string, SessionLifetime) (*Session, error) { return v, nil }
		m.store = adapter
		if _, e := m.Start(c, "a"); e != nil {
			t.Fatal(e)
		}
		age := duration / time.Second
		if duration%time.Second != 0 {
			age++
		}
		if age > 2147483647 {
			age = 2147483647
		}
		if r.Result().Cookies()[0].MaxAge != int(age) {
			t.Fatal(duration, r.Header())
		}
	}
}

func TestSessionCancellationAfterAdapter(t *testing.T) {
	for _, action := range []string{"create", "load", "rotate-load", "rotate", "revoke"} {
		t.Run(action, func(t *testing.T) {
			s := memorySessions(t, 4)
			old, e := s.Create(context.Background(), "a", defaultSessionOptions().Lifetime)
			if e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			adapter := s.Adapter()
			switch action {
			case "create":
				adapter.Create = func(c context.Context, subject string, lifetime SessionLifetime) (*Session, error) {
					v, e := s.Create(c, subject, lifetime)
					cancel()
					return v, e
				}
			case "load", "rotate-load":
				adapter.Load = func(c context.Context, id string) (*Session, error) { v, e := s.Load(c, id); cancel(); return v, e }
				adapter.Rotate = func(context.Context, string, string) (*Session, error) {
					t.Fatal("rotation followed cancellation")
					return nil, nil
				}
			case "rotate":
				adapter.Rotate = func(c context.Context, id, subject string) (*Session, error) {
					v, e := s.Rotate(c, id, subject)
					cancel()
					return v, e
				}
			case "revoke":
				adapter.Revoke = func(c context.Context, id string) error { e := s.Revoke(c, id); cancel(); return e }
			}
			m := sessionManager(t, adapter)
			c, r := sessionContext(defaultSessionOptions().CookieName + "=" + old.Id())
			c.Native().Request = c.Native().Request.WithContext(ctx)
			switch action {
			case "create":
				_, e = m.Start(c, "a")
			case "load":
				_, e = m.Current(c)
			case "rotate-load", "rotate":
				_, e = m.Rotate(c, "a")
			case "revoke":
				e = m.Logout(c)
			}
			if !errors.Is(e, context.Canceled) || len(r.Result().Cookies()) != 0 {
				t.Fatal(e, r.Header())
			}
		})
	}
}

func TestSessionHTTPExpiryCSRFAndStoreFailure(t *testing.T) {
	now := time.Now()
	s := memorySessions(t, 4)
	s.clock = func() time.Time { return now }
	m := sessionManager(t, s.Adapter())
	m.clock = func() time.Time { return now }
	old, e := s.Create(context.Background(), "a", sessionLife)
	if e != nil {
		t.Fatal(e)
	}
	a := createApplication()
	key := PrincipalKey[*Session]{Name: "session"}
	if e := testApplicationAuthenticate(a, key, AuthenticationOptions{Challenge: "Session"}, m.Authenticate); e != nil {
		t.Fatal(e)
	}
	if e := a.Csrf(defaultCSRFOptions(), func(c *Context) (string, error) {
		v, e := testContextPrincipal(c, key)
		if e != nil {
			return "", e
		}
		return v.CsrfToken(), nil
	}); e != nil {
		t.Fatal(e)
	}
	calls := 0
	a.Post("/update", func(c *Context) { calls++; c.Status(204) })
	h := http.Header{"Cookie": {defaultSessionOptions().CookieName + "=" + old.Id()}, "X-Csrf-Token": {old.CsrfToken()}}
	if r := corsRequest(a, "POST", "/update", h); r.Code != 204 || calls != 1 {
		t.Fatal(r.Code, r.Body.String())
	}
	now = now.Add(10 * time.Second)
	if r := corsRequest(a, "POST", "/update", h); r.Code != 401 || r.Header().Get("WWW-Authenticate") != "Session" || r.Header().Get("Cache-Control") != "no-store" || calls != 1 {
		t.Fatal(r.Code, r.Header(), r.Body.String())
	}
	s.Close()
	if r := corsRequest(a, "POST", "/update", h); r.Code != 500 || strings.Contains(r.Body.String(), "closed") || calls != 1 {
		t.Fatal(r.Code, r.Body.String())
	}
}

func TestSessionConcurrentReadDoesNotRestoreRotatedCookie(t *testing.T) {
	s := memorySessions(t, 2)
	m := sessionManager(t, s.Adapter())
	old, e := s.Create(context.Background(), "a", defaultSessionOptions().Lifetime)
	if e != nil {
		t.Fatal(e)
	}
	a := createApplication()
	loaded, finish, done := make(chan struct{}), make(chan struct{}), make(chan *httptest.ResponseRecorder, 1)
	a.GetResult("/slow", func(c *Context) error {
		v, e := m.Current(c)
		if e != nil {
			return e
		}
		close(loaded)
		select {
		case <-finish:
		case <-time.After(2 * time.Second):
			return errors.New("test release timed out")
		}
		c.Text(200, v.Subject())
		return nil
	})
	a.PostResult("/rotate", func(c *Context) error {
		v, e := m.Rotate(c, "a")
		if e != nil {
			return e
		}
		c.Text(200, v.CsrfToken())
		return nil
	})
	h := http.Header{"Cookie": {defaultSessionOptions().CookieName + "=" + old.Id()}}
	go func() { done <- corsRequest(a, "GET", "/slow", h) }()
	select {
	case <-loaded:
	case <-time.After(2 * time.Second):
		t.Fatal("read did not start")
	}
	r := corsRequest(a, "POST", "/rotate", h)
	close(finish)
	if r.Code != 200 || len(r.Result().Cookies()) != 1 || r.Result().Cookies()[0].Value == old.Id() {
		t.Fatal(r.Code, r.Header())
	}
	select {
	case read := <-done:
		if read.Code != 200 || read.Header().Get("Set-Cookie") != "" {
			t.Fatal(read.Code, read.Header())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("read did not finish")
	}
	if _, e := s.Load(context.Background(), old.Id()); !errors.Is(e, authenticationRequired()) {
		t.Fatal(e)
	}
}

func TestSessionMissingAdapterResults(t *testing.T) {
	for _, action := range []string{"create", "load", "rotate-load", "rotate"} {
		for _, canceled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/canceled=%t", action, canceled), func(t *testing.T) {
				store := memorySessions(t, 2)
				defer store.Close()
				old, err := store.Create(context.Background(), "alice", defaultSessionOptions().Lifetime)
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				rotations, revocations := 0, 0
				missing := func() (*Session, error) {
					if canceled {
						cancel()
					}
					return nil, nil
				}
				adapter := SessionStore{
					Create: func(context.Context, string, SessionLifetime) (*Session, error) { return missing() },
					Load: func(context.Context, string) (*Session, error) {
						if action == "load" || action == "rotate-load" {
							return missing()
						}
						return old, nil
					},
					Rotate: func(context.Context, string, string) (*Session, error) { rotations++; return missing() },
					Revoke: func(context.Context, string) error { revocations++; return nil },
				}
				manager := sessionManager(t, adapter)
				request, response := sessionContext(defaultSessionOptions().CookieName + "=" + old.Id())
				request.Native().Request = request.Native().Request.WithContext(ctx)
				var result *Session
				switch action {
				case "create":
					result, err = manager.Start(request, "alice")
				case "load":
					result, err = manager.Current(request)
				default:
					result, err = manager.Rotate(request, "alice")
				}
				if err == nil || result != nil || len(response.Result().Cookies()) != 0 {
					t.Fatal("missing adapter result succeeded or changed cookie", result, err, response.Header())
				}
				if canceled {
					if !errors.Is(err, context.Canceled) {
						t.Fatal("cancellation lost precedence", err)
					}
				} else if err.Error() != "session store returned a nil session" {
					t.Fatal("missing result lost its existing error", err)
				}
				if revocations != 0 || (action != "rotate" && rotations != 0) {
					t.Fatal("missing input reached rotation or cleanup", rotations, revocations)
				}
			})
		}
	}
}
