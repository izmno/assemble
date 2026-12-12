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
		{&item.Invalid{Message: "comment is required"}, 400, "comment is required"},
		{errors.New("accounts down"), 500, `"internal"`},
		{nil, 200, `"createdBy":"Grace"`},
	} {
		stub.err = tc.err
		status, raw = call(http.MethodPost, body)
		if status != tc.status || !strings.Contains(raw, tc.want) || (tc.status == 500 && strings.Contains(raw, "accounts")) || (tc.status == 200 && strings.Contains(raw, `"comment"`)) {
			t.Fatalf("%v %d %s", tc.err, status, raw)
		}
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
}

func (s *revStub) Decide(context.Context, string, review.Input) (items.Item, error) {
	return s.item, s.err
}
