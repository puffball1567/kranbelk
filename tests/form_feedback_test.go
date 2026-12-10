package kranbelk

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type feedbackRecord struct {
	Title  string
	Error  string
	Notice string
}

func TestFormFeedbackRoundTripAndFlashAdapter(t *testing.T) {
	store := memorySessions(t, 2)
	defer store.Close()
	first, err := store.Create(context.Background(), "", sessionLife)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Create(context.Background(), "", sessionLife)
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := sessionContext("")
	flash := store.FlashAdapter()
	fallback := feedbackRecord{Notice: "default"}
	got, err := testTakeFormFeedback(flash, ctx, first, "draft", fallback)
	if err != nil || got != fallback {
		t.Fatalf("missing flash: %+v, %v", got, err)
	}
	want := feedbackRecord{Title: "<draft>", Error: "Fix the title"}
	if err := putFormFeedback(flash, ctx, first, "draft", want); err != nil {
		t.Fatal(err)
	}
	got, err = testTakeFormFeedback(flash, ctx, second, "draft", fallback)
	if err != nil || got != fallback {
		t.Fatalf("flash crossed sessions: %+v, %v", got, err)
	}
	rotated, err := store.Rotate(context.Background(), first.Id(), "account")
	if err != nil {
		t.Fatal(err)
	}
	got, err = testTakeFormFeedback(flash, ctx, rotated, "draft", fallback)
	if err != nil || got != want {
		t.Fatalf("rotated flash: %+v, %v", got, err)
	}
	got, err = testTakeFormFeedback(flash, ctx, rotated, "draft", fallback)
	if err != nil || got != fallback {
		t.Fatalf("flash was not consumed once: %+v, %v", got, err)
	}
}

func TestFormFeedbackRejectsBadAdaptersAndPayloads(t *testing.T) {
	store := memorySessions(t, 1)
	defer store.Close()
	session, err := store.Create(context.Background(), "", sessionLife)
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := sessionContext("")
	flash := store.FlashAdapter()
	if err := putFormFeedback(SessionFlashStore{}, ctx, session, "draft", feedbackRecord{}); err == nil {
		t.Fatal("missing adapter was accepted")
	}
	if _, err := testTakeFormFeedback(flash, nil, session, "draft", feedbackRecord{}); err == nil {
		t.Fatal("nil context was accepted")
	}
	if err := putFormFeedback(flash, ctx, session, "", feedbackRecord{}); err == nil {
		t.Fatal("empty flash key was accepted")
	}
	if err := putFormFeedback(flash, ctx, session, "draft", feedbackRecord{Title: strings.Repeat("x", 16384)}); err == nil {
		t.Fatal("oversized feedback was accepted")
	}
	if err := putFormFeedback(flash, ctx, session, "draft", make(chan int)); err == nil {
		t.Fatal("unserializable feedback was accepted")
	}
	if err := store.PutFlash(context.Background(), session.Id(), "broken", "not json"); err != nil {
		t.Fatal(err)
	}
	if _, err := testTakeFormFeedback(flash, ctx, session, "broken", feedbackRecord{}); err == nil {
		t.Fatal("malformed feedback was accepted")
	}
	read, err := store.TakeFlash(context.Background(), session.Id(), "broken")
	if err != nil || read.Found {
		t.Fatalf("malformed feedback was not consumed: %+v, %v", read, err)
	}
	missingRead := SessionFlashStore{
		Put:  flash.Put,
		Take: func(context.Context, string, string) (*SessionFlashRead, error) { return nil, nil },
	}
	if _, err := testTakeFormFeedback(missingRead, ctx, session, "draft", feedbackRecord{}); err == nil {
		t.Fatal("nil adapter result was accepted")
	}
	backendFailure := errors.New("backend unavailable")
	failing := SessionFlashStore{
		Put:  func(context.Context, string, string, string) error { return backendFailure },
		Take: func(context.Context, string, string) (*SessionFlashRead, error) { return nil, backendFailure },
	}
	if err := putFormFeedback(failing, ctx, session, "draft", feedbackRecord{}); !errors.Is(err, backendFailure) {
		t.Fatalf("write error was lost: %v", err)
	}
	if _, err := testTakeFormFeedback(failing, ctx, session, "draft", feedbackRecord{}); !errors.Is(err, backendFailure) {
		t.Fatalf("read error was lost: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx.RequestContext())
	cancel()
	ctx.Native().Request = ctx.Native().Request.WithContext(canceled)
	if err := putFormFeedback(flash, ctx, session, "draft", feedbackRecord{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation was lost: %v", err)
	}
}

func TestFormFeedbackUsesCustomFlashCallbacks(t *testing.T) {
	store := memorySessions(t, 1)
	defer store.Close()
	session, err := store.Create(context.Background(), "", sessionLife)
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := sessionContext("")
	values := map[string]string{}
	flash := SessionFlashStore{
		Put: func(request context.Context, id, key, value string) error {
			if request != ctx.RequestContext() || id != session.Id() {
				t.Fatal("wrong request or session passed to flash adapter")
			}
			values[key] = value
			return nil
		},
		Take: func(request context.Context, id, key string) (*SessionFlashRead, error) {
			if request != ctx.RequestContext() || id != session.Id() {
				t.Fatal("wrong request or session passed to flash adapter")
			}
			value, found := values[key]
			delete(values, key)
			return NewSessionFlashRead(value, found), nil
		},
	}
	want := feedbackRecord{Notice: "Saved"}
	if err := putFormFeedback(flash, ctx, session, "notice", want); err != nil {
		t.Fatal(err)
	}
	got, err := testTakeFormFeedback(flash, ctx, session, "notice", feedbackRecord{})
	if err != nil || got != want {
		t.Fatalf("custom callback lost feedback: %+v, %v", got, err)
	}
	got, err = testTakeFormFeedback(flash, ctx, session, "notice", feedbackRecord{Notice: "fallback"})
	if err != nil || got.Notice != "fallback" {
		t.Fatalf("custom callback did not consume feedback: %+v, %v", got, err)
	}
}
