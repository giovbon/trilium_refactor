package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"trilium-go/internal/config"
	"trilium-go/internal/service"
	"trilium-go/internal/store"
)

type testServer struct {
	t      *testing.T
	http   *httptest.Server
	client *http.Client
	jar    *cookiejar.Jar
	csrf   string
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/trilium.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := config.Default()
	cfg.DisableCSRF = false
	cfg.LegacyBackendURL = ""
	cfg.LegacyAutostart = false
	cfg.SessionTTL = 24 * time.Hour
	svc := service.New(st, cfg)
	if _, err := svc.EnsureInitialized(context.Background()); err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	srv := httptest.NewServer(New(svc, cfg).Handler())
	t.Cleanup(srv.Close)
	ts := &testServer{t: t, http: srv, client: client, jar: jar}
	ts.setPassword("test1234")
	ts.login("test1234")
	ts.csrf = ts.bootstrapCSRF()
	return ts
}

func (ts *testServer) request(method, path string, body any) *http.Response {
	ts.t.Helper()
	var reader io.Reader
	if body != nil {
		if s, ok := body.(string); ok {
			reader = strings.NewReader(s)
		} else {
			data, err := json.Marshal(body)
			if err != nil {
				ts.t.Fatal(err)
			}
			reader = bytes.NewReader(data)
		}
	}
	req, err := http.NewRequest(method, ts.http.URL+path, reader)
	if err != nil {
		ts.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if ts.csrf != "" && method != http.MethodGet {
		req.Header.Set("x-csrf-token", ts.csrf)
	}
	resp, err := ts.client.Do(req)
	if err != nil {
		ts.t.Fatal(err)
	}
	return resp
}

func (ts *testServer) setPassword(password string) {
	ts.t.Helper()
	resp, err := ts.client.PostForm(ts.http.URL+"/set-password", url.Values{"password1": {password}, "password2": {password}})
	if err != nil {
		ts.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		ts.t.Fatalf("set-password status = %d", resp.StatusCode)
	}
}

func (ts *testServer) login(password string) {
	ts.t.Helper()
	resp, err := ts.client.PostForm(ts.http.URL+"/login", url.Values{"password": {password}})
	if err != nil {
		ts.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		ts.t.Fatalf("login status = %d", resp.StatusCode)
	}
}

func (ts *testServer) bootstrapCSRF() string {
	ts.t.Helper()
	resp := ts.request(http.MethodGet, "/bootstrap", nil)
	defer resp.Body.Close()
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		ts.t.Fatal(err)
	}
	if payload["loggedIn"] != true {
		ts.t.Fatalf("bootstrap not logged in: %#v", payload["loggedIn"])
	}
	token, _ := payload["csrfToken"].(string)
	if token == "" {
		ts.t.Fatal("missing csrf token")
	}
	return token
}

func (ts *testServer) json(method, path string, body any, expected int) map[string]any {
	ts.t.Helper()
	resp := ts.request(method, path, body)
	defer resp.Body.Close()
	if resp.StatusCode != expected {
		data, _ := io.ReadAll(resp.Body)
		ts.t.Fatalf("%s %s status = %d, want %d, body=%s", method, path, resp.StatusCode, expected, string(data))
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out
}

func TestBootstrapAndAuthFlow(t *testing.T) {
	ts := newTestServer(t)

	resp := ts.request(http.MethodGet, "/api/tree", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tree status = %d", resp.StatusCode)
	}
	if resp.Header.Get("trilium-max-entity-change-id") == "" {
		t.Fatal("missing max entity change header")
	}
	var tree service.TreeResponse
	if err := json.NewDecoder(resp.Body).Decode(&tree); err != nil {
		t.Fatal(err)
	}
	foundRoot := false
	for _, n := range tree.Notes {
		if n.NoteID == "root" {
			foundRoot = true
		}
	}
	if !foundRoot {
		t.Fatal("root note missing from tree")
	}

	noCSRF, _ := http.NewRequest(http.MethodPost, ts.http.URL+"/api/notes/root/children?target=into", strings.NewReader(`{"title":"x","content":""}`))
	noCSRF.Header.Set("Content-Type", "application/json")
	resp2, err := ts.client.Do(noCSRF)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusForbidden {
		t.Fatalf("missing csrf status = %d, want 403", resp2.StatusCode)
	}
}

func TestNoteLifecycleAndWebSocket(t *testing.T) {
	ts := newTestServer(t)

	u, _ := url.Parse(ts.http.URL)
	wsURL := "ws" + strings.TrimPrefix(ts.http.URL, "http") + "/ws"
	header := http.Header{}
	var cookieParts []string
	for _, c := range ts.jar.Cookies(u) {
		cookieParts = append(cookieParts, c.Name+"="+c.Value)
	}
	header.Set("Cookie", strings.Join(cookieParts, "; "))
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(map[string]any{"type": "csrf-token", "token": ts.csrf}); err != nil {
		t.Fatal(err)
	}

	created := ts.json(http.MethodPost, "/api/notes/root/children?target=into", map[string]any{
		"title": "Hello", "content": "<p>Hi</p>", "type": "text", "mime": "text/html",
	}, http.StatusOK)
	note, _ := created["note"].(map[string]any)
	noteID, _ := note["noteId"].(string)
	if noteID == "" {
		t.Fatalf("missing noteId: %#v", created)
	}

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var message map[string]any
	if err := conn.ReadJSON(&message); err != nil {
		t.Fatalf("reading ws update: %v", err)
	}
	if message["type"] != "frontend-update" {
		t.Fatalf("ws message type = %#v", message["type"])
	}

	// Read content blob.
	resp := ts.request(http.MethodGet, "/api/notes/"+noteID+"/blob", nil)
	var blob map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&blob)
	resp.Body.Close()
	if blob["content"] != "<p>Hi</p>" {
		t.Fatalf("blob content = %#v", blob["content"])
	}

	// Update data.
	resp = ts.request(http.MethodPut, "/api/notes/"+noteID+"/data", map[string]any{"content": "<p>Updated</p>"})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("update data status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Title.
	renamed := ts.json(http.MethodPut, "/api/notes/"+noteID+"/title", map[string]any{"title": "Renamed"}, http.StatusOK)
	if renamed["title"] != "Renamed" {
		t.Fatalf("title = %#v", renamed["title"])
	}

	// Attribute set/get.
	ts.json(http.MethodPut, "/api/notes/"+noteID+"/set-attribute", map[string]any{"type": "label", "name": "tag", "value": "one"}, http.StatusNoContent)
	attrsResp := ts.request(http.MethodGet, "/api/notes/"+noteID+"/attributes", nil)
	var attrs []map[string]any
	_ = json.NewDecoder(attrsResp.Body).Decode(&attrs)
	attrsResp.Body.Close()
	found := false
	for _, a := range attrs {
		if a["name"] == "tag" && a["value"] == "one" {
			found = true
		}
	}
	if !found {
		t.Fatalf("attribute not found: %#v", attrs)
	}

	// Revisions.
	revResult := ts.json(http.MethodPost, "/api/notes/"+noteID+"/revision", map[string]any{"description": "manual"}, http.StatusOK)
	if revResult["revisionId"] == nil {
		t.Fatalf("missing revisionId: %#v", revResult)
	}

	// Attachment.
	att := ts.json(http.MethodPost, "/api/notes/"+noteID+"/attachments", map[string]any{
		"role": "file", "mime": "text/plain", "title": "a.txt", "content": "hello",
	}, http.StatusNoContent)
	_ = att
	attsResp := ts.request(http.MethodGet, "/api/notes/"+noteID+"/attachments", nil)
	var atts []map[string]any
	_ = json.NewDecoder(attsResp.Body).Decode(&atts)
	attsResp.Body.Close()
	if len(atts) != 1 || atts[0]["title"] != "a.txt" {
		t.Fatalf("attachments = %#v", atts)
	}

	// Recent notes.
	ts.json(http.MethodPost, "/api/recent-notes", map[string]any{"noteId": noteID, "notePath": "root/" + noteID}, http.StatusNoContent)

	// Options update.
	ts.json(http.MethodPut, "/api/options/theme/next-dark", nil, http.StatusNoContent)
	resp = ts.request(http.MethodGet, "/api/options", nil)
	var opts map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&opts)
	resp.Body.Close()
	if opts["theme"] != "next-dark" {
		t.Fatalf("theme option = %q", opts["theme"])
	}

	// Delete/undelete preview and action.
	preview := ts.json(http.MethodPost, "/api/delete-notes-preview", map[string]any{
		"branchIdsToDelete": []string{"root_" + noteID}, "deleteAllClones": false,
	}, http.StatusOK)
	if ids, ok := preview["noteIdsToBeDeleted"].([]any); !ok || len(ids) == 0 {
		t.Fatalf("delete preview = %#v", preview)
	}
	ts.json(http.MethodDelete, "/api/notes/"+noteID+"?taskId=t1", nil, http.StatusNoContent)
	undeleted := ts.json(http.MethodPut, "/api/notes/"+noteID+"/undelete", map[string]any{}, http.StatusOK)
	if undeleted["undeleted"] != true {
		t.Fatalf("undelete result = %#v", undeleted)
	}
}

func TestInvalidLoginAndProtectedEndpoints(t *testing.T) {
	ts := newTestServer(t)
	ts.client.Jar = nil
	resp, err := ts.client.PostForm(ts.http.URL+"/login", url.Values{"password": {"wrong"}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong login status = %d", resp.StatusCode)
	}
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body["success"] != false || body["factor"] != "password" {
		t.Fatalf("login error body = %#v", body)
	}
	resp2, err := ts.client.Get(ts.http.URL + "/api/options")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated api status = %d", resp2.StatusCode)
	}
}
