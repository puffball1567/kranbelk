package kranbelk

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
)

func TestReadinessScopeAndOutcomeMatrix(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for _, failure := range []bool{false, true} {
			for _, customError := range []bool{false, true} {
				app := NewApplication().RequestIDs(false)
				var entry RequestLog
				app.OnRequestLog(func(value RequestLog) { entry = value })
				called, errorHandled := false, false
				if customError {
					app.OnError(func(c *Context, err error) { errorHandled = true; c.Text(500, "should not replace readiness") })
				}
				check := func(ctx context.Context) error {
					called = true
					if failure {
						return errors.New("private-database-credentials")
					}
					return nil
				}
				path := "/ready"
				var err error
				if grouped {
					err = app.Group("/internal").Readiness(path, check)
					path = "/internal/ready"
				} else {
					err = app.Readiness(path, check)
				}
				if err != nil {
					t.Fatal(err)
				}
				response, err := app.TestClient().Get(path)
				if err != nil || !called || errorHandled {
					t.Fatalf("readiness check = %v, called=%v, error handler=%v", err, called, errorHandled)
				}
				status, body, errorCount := 200, `{"status":"ready"}`, 0
				if failure {
					status, body, errorCount = 503, `{"status":"not_ready"}`, 1
				}
				if response.Status() != status || response.Body() != body || entry.Status != status || entry.ErrorCount != errorCount || entry.RequestID != response.Header("X-Request-ID") {
					t.Fatalf("readiness response = %d %q; log = %+v", response.Status(), response.Body(), entry)
				}
				if grouped {
					outside, err := app.TestClient().Get("/ready")
					if err != nil || outside.Status() != 404 {
						t.Fatal("group readiness leaked outside its scope")
					}
				}
			}
		}
	}
}

func TestReadinessConfigurationAndRequestContext(t *testing.T) {
	app := NewApplication()
	group := app.Group("/internal")
	check := func(ctx context.Context) error { return nil }
	for _, path := range []string{"", "ready"} {
		if app.Readiness(path, check) == nil || group.Readiness(path, check) == nil {
			t.Fatal("relative readiness path accepted")
		}
	}
	if app.Readiness("/ready", nil) == nil || group.Readiness("/ready", nil) == nil || len(app.Routes()) != 0 {
		t.Fatal("invalid readiness configuration changed routes")
	}
	type contextKey struct{}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), contextKey{}, "request-value"))
	cancel()
	if err := app.Readiness("/ready", func(received context.Context) error {
		if received != ctx || received.Value(contextKey{}) != "request-value" {
			t.Error("request context was replaced")
		}
		return received.Err()
	}); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	app.Native().ServeHTTP(response, httptest.NewRequest("GET", "/ready", nil).WithContext(ctx))
	if response.Code != 503 {
		t.Fatalf("canceled check = %d", response.Code)
	}
}
