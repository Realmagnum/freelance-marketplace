package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/api-gateway/usecase"
)

type fakeMatcher struct {
	calls    int
	taskID   string
	workerID string
	reason   string
	eventID  string
	err      error
}

func (f *fakeMatcher) RejectOffer(_ context.Context, taskID, workerID, reason string) (string, error) {
	f.calls++
	f.taskID = taskID
	f.workerID = workerID
	f.reason = reason
	if f.err != nil {
		return "", f.err
	}
	return f.eventID, nil
}

func newHTTPHandler(matcher *fakeMatcher) *GatewayHTTPHandler {
	uc := usecase.NewGatewayUseCase(nil, matcher)
	return NewGatewayHTTPHandler(uc)
}

func TestHandleRejectOfferAcceptsValidRequest(t *testing.T) {
	matcher := &fakeMatcher{eventID: "offer.rejected:task-1:worker-1"}
	h := newHTTPHandler(matcher)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/offers/reject", strings.NewReader(`{"task_id":"task-1","worker_id":"worker-1","reason":"busy"}`))
	rec := httptest.NewRecorder()
	h.HandleRejectOffer(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body=%s", rec.Code, rec.Body.String())
	}
	if matcher.calls != 1 || matcher.taskID != "task-1" || matcher.workerID != "worker-1" || matcher.reason != "busy" {
		t.Fatalf("unexpected matcher call: calls=%d task=%q worker=%q reason=%q", matcher.calls, matcher.taskID, matcher.workerID, matcher.reason)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["accepted"] != true {
		t.Fatalf("accepted = %v, want true", body["accepted"])
	}
	if body["event_id"] != "offer.rejected:task-1:worker-1" {
		t.Fatalf("event_id = %v", body["event_id"])
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type = %q", ct)
	}
}

func TestHandleRejectOfferRejectsMalformedAndMissingIDs(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "malformed json", body: `{"task_id":`},
		{name: "missing task id", body: `{"worker_id":"worker-1"}`},
		{name: "missing worker id", body: `{"task_id":"task-1"}`},
		{name: "blank both", body: `{"task_id":"  ","worker_id":" "}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			matcher := &fakeMatcher{eventID: "should-not-be-used"}
			h := newHTTPHandler(matcher)

			req := httptest.NewRequest(http.MethodPost, "/api/v1/offers/reject", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			h.HandleRejectOffer(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
			if matcher.calls != 0 {
				t.Fatalf("matcher called %d times, want 0", matcher.calls)
			}
		})
	}
}

func TestHandleRejectOfferRejectsNonPostMethod(t *testing.T) {
	matcher := &fakeMatcher{}
	h := newHTTPHandler(matcher)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/offers/reject", nil)
	rec := httptest.NewRecorder()
	h.HandleRejectOffer(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
	if matcher.calls != 0 {
		t.Fatalf("matcher called %d times, want 0", matcher.calls)
	}
}

func TestHandleRejectOfferReturnsInternalErrorWhenUpstreamFails(t *testing.T) {
	matcher := &fakeMatcher{err: errors.New("matching unavailable")}
	h := newHTTPHandler(matcher)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/offers/reject", strings.NewReader(`{"task_id":"task-1","worker_id":"worker-1"}`))
	rec := httptest.NewRecorder()
	h.HandleRejectOffer(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if matcher.calls != 1 {
		t.Fatalf("matcher calls = %d, want 1", matcher.calls)
	}
}
