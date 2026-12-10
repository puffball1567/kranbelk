package kranbelk

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/gin-gonic/gin/binding"
)

// These DTOs are Go test types. Production native DTOs supply their own
// concretely typed reader and checked constructor, exercised by KM fixtures.
func testInput[T any](create func() T) RequestInput[T] {
	if create == nil {
		return RequestInput[T]{}
	}
	return createRequestInput(func(source *InputSource) (T, error) {
		raw := create()
		var err error
		switch source.Kind() {
		case "json":
			var decoder *json.Decoder
			decoder, err = source.JsonDecoder()
			if err == nil {
				err = decoder.Decode(&raw)
			}
			if err == nil && binding.Validator != nil {
				err = binding.Validator.ValidateStruct(&raw)
			}
		case "uri":
			err = binding.Uri.BindUri(source.UriValues(), &raw)
		default:
			err = source.Binder().Bind(source.Request(), &raw)
		}
		return raw, err
	}, func(raw T) (T, error) { return raw, nil })
}

func testBind[T any](ctx *Context, target *T, read func(*Context, RequestInput[T]) (T, error)) error {
	if target == nil {
		return errors.New("binding target must not be nil")
	}
	value, err := read(ctx, testInput(func() T { var value T; return value }))
	if err == nil {
		*target = value
	}
	return err
}
func testBindJSON[T any](c *Context, t *T) error { return testBind(c, t, ContextBindJSON[T]) }
func testBindJSONStrict[T any](c *Context, t *T) error {
	return testBind(c, t, ContextBindJSONStrict[T])
}
func testBindQuery[T any](c *Context, t *T) error { return testBind(c, t, ContextBindQuery[T]) }
func testBindURI[T any](c *Context, t *T) error   { return testBind(c, t, ContextBindURI[T]) }
func testBindForm[T any](c *Context, t *T) error  { return testBind(c, t, ContextBindForm[T]) }

func testDecode[T any](payload []byte) (T, error) {
	var value T
	err := json.Unmarshal(payload, &value)
	return value, err
}
func testGetCachedJSON[T any](s CacheStore, c context.Context, n, k string, f T) (T, error) {
	return getCachedJSON(s, c, n, k, f, testDecode[T])
}
func testTakeFormFeedback[T any](s SessionFlashStore, c *Context, session *Session, k string, f T) (T, error) {
	return takeFormFeedback(s, c, session, k, f, testDecode[T])
}

func testValidatedJSONRequest[T, I any](c func() T, r func(*Context, T) ([]I, error), h func(*Context, T) error) (func(*Context) error, error) {
	return validatedJSONRequest(testInput(c), r, h)
}
func testValidatedQueryRequest[T, I any](c func() T, r func(*Context, T) ([]I, error), h func(*Context, T) error) (func(*Context) error, error) {
	return validatedQueryRequest(testInput(c), r, h)
}
func testValidatedURIRequest[T, I any](c func() T, r func(*Context, T) ([]I, error), h func(*Context, T) error) (func(*Context) error, error) {
	return validatedURIRequest(testInput(c), r, h)
}
func testValidatedFormRequest[T, I any](c func() T, r func(*Context, T) ([]I, error), f func(*Context, T, []I) error, h func(*Context, T) error) (func(*Context) error, error) {
	return validatedFormRequest(testInput(c), r, f, h)
}
func testValidatedUploadRequest[T, I any](c func() T, field string, max int64, r func(*Context, T, []byte) ([]I, error), f func(*Context, T, []I) error, h func(*Context, T, []byte) error) (func(*Context) error, error) {
	return validatedUploadRequest(testInput(c), field, max, r, f, h)
}

func testValidatedRequest[T, I any](create func() T, bind func(*Context, *T) error, rules func(*Context, T) ([]I, error), invalid func(*Context, T, []I) error, handle func(*Context, T) error, code string) (func(*Context) error, error) {
	var read func(*Context, RequestInput[T]) (T, error)
	if bind != nil {
		read = func(ctx *Context, _ RequestInput[T]) (T, error) {
			value := create()
			if nilInterface(value) {
				return value, nil
			}
			return value, bind(ctx, &value)
		}
	}
	return validatedRequest(testInput(create), read, rules, invalid, handle, code)
}
