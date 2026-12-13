package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/item"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"  // pragma: allowlist secret
)

func TestReviewItemHTTP(t *testing.T) {
	stub := &revStub{item: items.Item{ID: "item-1", Title: "Dark mode", CreatedBy: "Grace", Status: "in_progress"}}
	h := httpapi.Router(httpapi.New(nil, nil, nil, stub, nil, nil, nil))
	call := func(method, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/v1/items/item-1/review", strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	body := `{"userId":"user-ada","decision":"approve"}`
	status, raw := call(http.MethodPost, `not-json`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "invalid JSON body") {
		t.Fatalf("%d %s", status, raw)
	}
	for _, tc := range []struct {
		err    error
		status int
		want   string
	}{
		{review.ErrItemNotFound, 404, "item not found"},
		{review.ErrUnknownUser, 400, "unknown user"},
		{review.ErrNotReviewable, 409, `"not_reviewable"`},
		{review.ErrOpenQuestions, 409, `"open_questions"`},
		{review.ErrSendBackNotAllowed, 409, `"send_back_not_allowed"`},
		{review.ErrInspectionBlocking, 409, `"inspection_blocking"`},
		{&item.Invalid{Message: "comment is required"}, 400, "comment is required"},
		{&item.Invalid{Message: "decision must be approve, request_changes or send_back"}, 400, "decision must be approve, request_changes or send_back"},
		{&item.Invalid{Message: "targetStationId is required for send_back"}, 400, "targetStationId is required for send_back"},
		{&item.Invalid{Message: "targetStationId is only allowed with send_back"}, 400, "targetStationId is only allowed with send_back"},
		{errors.New("accounts down"), 500, `"internal"`},
		{nil, 200, `"createdBy":"Grace"`},
	} {
		stub.err = tc.err
		status, raw = call(http.MethodPost, body)
		if status != tc.status || !strings.Contains(raw, tc.want) || (tc.status == 500 && strings.Contains(raw, "accounts")) || (tc.status == 200 && strings.Contains(raw, `"comment"`)) {
			t.Fatalf("%v %d %s", tc.err, status, raw)
		}
	}
	stub.err = review.ErrInspectionBlocking
	status, raw = call(http.MethodPost, body)
	if status != http.StatusConflict || !strings.Contains(raw, `"inspection_blocking"`) || !strings.Contains(raw, "a major inspection finding blocks approval") {
		t.Fatalf("%d %s", status, raw)
	}
	stub.err = review.ErrSendBackNotAllowed
	status, raw = call(http.MethodPost, body)
	if status != http.StatusConflict || !strings.Contains(raw, `"send_back_not_allowed"`) || !strings.Contains(raw, "this station does not allow sending back to that station") {
		t.Fatalf("%d %s", status, raw)
	}
	stub.err = nil
	status, raw = call(http.MethodPost, `{"userId":"user-ada","decision":"send_back","comment":"fix","targetStationId":"station-a"}`)
	if status != http.StatusOK || stub.in.Decision != review.DecisionSendBack || stub.in.TargetStationID == nil || *stub.in.TargetStationID != "station-a" || stub.in.Comment == nil || *stub.in.Comment != "fix" {
		t.Fatalf("%d %s %+v", status, raw, stub.in)
	}
	status, raw = call(http.MethodPost, `{"userId":"user-ada","decision":"approve","targetStationId":null}`)
	if status != http.StatusOK || stub.in.Decision != review.DecisionApprove || stub.in.TargetStationID != nil {
		t.Fatalf("%d %s %+v", status, raw, stub.in)
	}
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		status, raw = call(method, "")
		if status != http.StatusMethodNotAllowed || !strings.Contains(raw, `"method_not_allowed"`) {
			t.Fatalf("%s %d %s", method, status, raw)
		}
	}
}

type revStub struct {
	err  error
	item items.Item
	in   review.Input
}

func (s *revStub) Decide(_ context.Context, _ string, in review.Input) (items.Item, error) {
	s.in = in
	return s.item, s.err
}
