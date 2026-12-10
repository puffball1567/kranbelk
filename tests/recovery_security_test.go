package kranbelk

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRecoveryDoesNotDumpSecretsInAnyGinMode(t *testing.T) {
	previousWriter, previousMode := gin.DefaultErrorWriter, gin.Mode()
	defer func() { gin.DefaultErrorWriter = previousWriter; gin.SetMode(previousMode) }()
	for _, mode := range []string{gin.DebugMode, gin.ReleaseMode} {
		for _, value := range []any{"private-panic-payload", errors.New("private-panic-error"), http.ErrAbortHandler} {
			var output bytes.Buffer
			gin.DefaultErrorWriter = &output
			gin.SetMode(mode)
			app := createApplication()
			var entries []RequestLog
			app.OnRequestLog(func(entry RequestLog) { entries = append(entries, entry) })
			app.Post("/panic", func(*Context) { panic(value) })
			request := httptest.NewRequest("POST", "/panic?reset_token=private-query-token", strings.NewReader("password=private-body-password"))
			request.Header.Set("Cookie", "session=private-session-id")
			request.Header.Set("Authorization", "Bearer private-authorization")
			request.Header.Set("X-CSRF-Token", "private-csrf-token")
			response := httptest.NewRecorder()
			app.Native().ServeHTTP(response, request)
			if value != http.ErrAbortHandler && response.Code != 500 {
				t.Fatal("panic did not produce server error", response.Code)
			}
			if output.Len() != 0 || strings.Contains(response.Body.String(), "private-") {
				t.Fatal("panic leaked sensitive data to native logs or response", output.String(), response.Body.String())
			}
			if len(entries) != 1 || entries[0].Route != "/panic" || entries[0].Status != response.Code {
				t.Fatal("safe request metadata was not retained", entries)
			}
		}
	}
}
