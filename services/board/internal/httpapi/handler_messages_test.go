package httpapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages" // pragma: allowlist secret
)

const (
	msgAda     = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	msgBob     = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	msgItem    = "11111111-1111-4111-8111-111111111111"
	msgStation = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

func TestMessagesHTTP(t *testing.T) {
	mem := newMsgMem()
	mem.names[msgAda] = "Ada"
	mem.names[msgBob] = "Grace"
	mem.add(msgItem, nil)
	svc := messages.New(mem, mem)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), svc, nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	url := srv.URL + "/v1/items/" + msgItem + "/messages"

	status, raw := getRaw(t, url)
	if status != http.StatusOK || !strings.Contains(raw, `"messages":[]`) {
		t.Fatalf("empty %d %s", status, raw)
	}
	status, raw = postRaw(t, url, `{"kind":"question","role":"human","createdBy":"`+strings.ToUpper(msgAda)+`","body":"  Ship it?  ","replyTo":null}`)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	var created apiMessage
	if err := json.Unmarshal([]byte(raw), &created); err != nil {
		t.Fatal(err)
	}
	if created.Kind != "question" || created.Author != "Ada" || created.CreatedBy != msgAda || created.Body != "Ship it?" || created.StationID != nil || created.ReplyTo != nil || created.Resolved || created.CreatedAt.IsZero() {
		t.Fatalf("%+v", created)
	}
	if !strings.Contains(raw, `"stationId":null`) || !strings.Contains(raw, `"replyTo":null`) || !strings.Contains(raw, `"resolved":false`) {
		t.Fatalf("json %s", raw)
	}
	reply := created.ID
	status, raw = postRaw(t, url, `{"kind":"answer","role":"builder","createdBy":"`+msgBob+`","body":"Yes","replyTo":"`+strings.ToUpper(reply)+`"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"replyTo":"`+reply+`"`) {
		t.Fatalf("answer %d %s", status, raw)
	}
	mem.names[msgAda] = "Ada King"
	status, raw = getRaw(t, url+"?stationId=inbox")
	var listed struct {
		Messages []apiMessage `json:"messages"`
	}
	if err := json.Unmarshal([]byte(raw), &listed); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || len(listed.Messages) != 2 || !listed.Messages[0].Resolved || listed.Messages[0].Author != "Ada King" || listed.Messages[1].Resolved || listed.Messages[1].Author != "Grace" {
		t.Fatalf("%d %+v", status, listed.Messages)
	}
	mem.set(msgItem, ptrStr(msgStation))
	status, raw = postRaw(t, url, `{"kind":"comment","role":"inspector","createdBy":"`+msgAda+`","body":"Moved"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"stationId":"`+msgStation+`"`) {
		t.Fatalf("comment %d %s", status, raw)
	}
	status, raw = getRaw(t, url)
	if err := json.Unmarshal([]byte(raw), &listed); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || len(listed.Messages) != 1 || listed.Messages[0].Body != "Moved" {
		t.Fatalf("current %d %+v", status, listed.Messages)
	}
	status, raw = getRaw(t, url+"?stationId="+strings.ToUpper(msgStation))
	if status != http.StatusOK || !strings.Contains(raw, `"Moved"`) {
		t.Fatalf("station %d %s", status, raw)
	}
}

func TestMessagesRejected(t *testing.T) {
	mem := newMsgMem()
	mem.names[msgAda] = "Ada"
	mem.add(msgItem, nil)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), messages.New(mem, mem), nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	url := srv.URL + "/v1/items/" + msgItem + "/messages"
	missing := srv.URL + "/v1/items/22222222-2222-4222-8222-222222222222/messages"
	cases := []struct {
		name   string
		method string
		url    string
		body   string
		status int
		want   string
	}{
		{"json", http.MethodPost, url, `not-json`, 400, `"invalid_request"`},
		{"extra", http.MethodPost, url, `{"kind":"comment","role":"human","createdBy":"` + msgAda + `","body":"Hi","extra":1}`, 400, `"invalid_request"`},
		{"kind", http.MethodPost, url, `{"kind":"note","role":"human","createdBy":"` + msgAda + `","body":"Hi"}`, 400, "kind must be"},
		{"role", http.MethodPost, url, `{"kind":"comment","role":"guest","createdBy":"` + msgAda + `","body":"Hi"}`, 400, "role must be"},
		{"body", http.MethodPost, url, `{"kind":"comment","role":"human","createdBy":"` + msgAda + `","body":"  "}`, 400, "body is required"},
		{"long", http.MethodPost, url, `{"kind":"comment","role":"human","createdBy":"` + msgAda + `","body":"` + strings.Repeat("a", 10001) + `"}`, 400, "at most 10000"},
		{"user", http.MethodPost, url, `{"kind":"comment","role":"human","createdBy":"ada","body":"Hi"}`, 400, "createdBy must be"},
		{"reply", http.MethodPost, url, `{"kind":"comment","role":"human","createdBy":"` + msgAda + `","body":"Hi","replyTo":"` + msgAda + `"}`, 400, "only allowed"},
		{"answer", http.MethodPost, url, `{"kind":"answer","role":"human","createdBy":"` + msgAda + `","body":"Hi"}`, 400, "replyTo is required"},
		{"unknown user", http.MethodPost, url, `{"kind":"comment","role":"human","createdBy":"` + msgBob + `","body":"Hi"}`, 400, "unknown user"},
		{"station", http.MethodGet, url + "?stationId=Inbox", "", 400, "stationId must be"},
		{"blank station", http.MethodGet, url + "?stationId=", "", 400, "stationId must be"},
		{"repeated", http.MethodGet, url + "?stationId=inbox&stationId=inbox", "", 400, `"invalid_request"`},
		{"missing get", http.MethodGet, missing, "", 404, `"not_found"`},
		{"missing post", http.MethodPost, missing, `{"kind":"comment","role":"human","createdBy":"` + msgAda + `","body":"Hi"}`, 404, "item not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var status int
			var raw string
			if tc.method == http.MethodGet {
				status, raw = getRaw(t, tc.url)
			} else {
				status, raw = postRaw(t, tc.url, tc.body)
			}
			if status != tc.status || !strings.Contains(raw, tc.want) || !strings.Contains(raw, `"code"`) {
				t.Fatalf("%d %s", status, raw)
			}
		})
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/items/"+msgItem+"/messages?stationId=inbox&stationId=inbox", nil)
	rec := httptest.NewRecorder()
	inbox := "inbox"
	httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, nil, nil, nil, nil, nil).ListMessages(rec, req, msgItem, httpapi.ListMessagesParams{StationId: &inbox})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
		t.Fatalf("direct %d %s", rec.Code, rec.Body.String())
	}
}

type apiMessage struct {
	ID        string    `json:"id"`
	StationID *string   `json:"stationId"`
	Kind      string    `json:"kind"`
	CreatedBy string    `json:"createdBy"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	ReplyTo   *string   `json:"replyTo"`
	Resolved  bool      `json:"resolved"`
	CreatedAt time.Time `json:"createdAt"`
}

func postRaw(t *testing.T, url, body string) (int, string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(raw)
}

func getRaw(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(raw)
}

func ptrStr(s string) *string { return &s }

type msgMem struct {
	items map[string]*string
	rows  []messages.Record
	names map[string]string
}

func newMsgMem() *msgMem {
	return &msgMem{items: map[string]*string{}, names: map[string]string{}}
}

func (m *msgMem) add(id string, station *string) { m.items[id] = station }

func (m *msgMem) set(id string, station *string) { m.items[id] = station }

func (m *msgMem) GetItemPlacement(_ context.Context, id string) (messages.Placement, error) {
	station, ok := m.items[id]
	if !ok {
		return messages.Placement{}, sql.ErrNoRows
	}
	return messages.Placement{ID: id, StationID: station}, nil
}

func (m *msgMem) Get(_ context.Context, id string) (messages.Record, error) {
	for _, rec := range m.rows {
		if rec.ID == id {
			rec.HasReply = m.hasReply(id)
			return rec, nil
		}
	}
	return messages.Record{}, sql.ErrNoRows
}

func (m *msgMem) Insert(_ context.Context, rec messages.Record) error {
	m.rows = append(m.rows, rec)
	return nil
}

func (m *msgMem) ListInbox(_ context.Context, itemID string) ([]messages.Record, error) {
	return m.list(itemID, true, ""), nil
}

func (m *msgMem) ListStation(_ context.Context, itemID, stationID string) ([]messages.Record, error) {
	return m.list(itemID, false, stationID), nil
}

func (m *msgMem) list(itemID string, inbox bool, stationID string) []messages.Record {
	out := make([]messages.Record, 0)
	for _, rec := range m.rows {
		if rec.ItemID != itemID {
			continue
		}
		if inbox && rec.StationID != nil {
			continue
		}
		if !inbox && (rec.StationID == nil || *rec.StationID != stationID) {
			continue
		}
		rec.HasReply = m.hasReply(rec.ID)
		out = append(out, rec)
	}
	return out
}

func (m *msgMem) hasReply(id string) bool {
	for _, rec := range m.rows {
		if rec.ReplyTo != nil && *rec.ReplyTo == id {
			return true
		}
	}
	return false
}

func (m *msgMem) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := m.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}
