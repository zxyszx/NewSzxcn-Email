package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDatabaseFailureIsNotReportedAsBadCredentials(t *testing.T) {
	for _, tc := range []struct{ name, table, path, body, token string }{
		{"login", "users", "/api/auth/login", `{"email":"admin@lanqin.local","password":"wrong"}`, ""},
		{"api token", "api_tokens", "/api/open/v1/subnest/mailboxes", "", "lq_fixture"},
		{"shared inbox", "inbox_shares", "/api/shared-inbox", "", "nis_fixture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp(t)
			stopTestWorkers(a)
			if _, err := a.db.Exec(`DROP TABLE ` + tc.table); err != nil {
				t.Fatal(err)
			}
			method := "GET"
			if tc.body != "" {
				method = "POST"
			}
			req := httptest.NewRequest(method, tc.path, strings.NewReader(tc.body))
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			a.Router().ServeHTTP(w, req)
			if w.Code != http.StatusServiceUnavailable {
				t.Fatal(w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "no such table") || strings.Contains(w.Body.String(), "密码错误") {
				t.Fatal("database failure misreported or leaked", w.Body.String())
			}
		})
	}
}
func TestHealthDetectsUnavailableDatabaseConnection(t *testing.T) {
	a := newTestApp(t)
	stopTestWorkers(a)
	conn, err := a.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	a.Router().ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil).WithContext(ctx))
	if w.Code != 503 {
		t.Fatal("blocked database reported healthy", w.Code)
	}
	conn.Close()
	w = httptest.NewRecorder()
	a.Router().ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
}
func TestSubNestGrantAndTokenSurviveRestart(t *testing.T) {
	a := newTestApp(t)
	stopTestWorkers(a)
	cfg := a.config()
	_, mb := defaultAdminUserAndMailbox(t, a)
	inbox, err := a.ensureFolder(context.Background(), mb.ID, "Inbox")
	if err != nil {
		t.Fatal(err)
	}
	sharedID := insertSubNestTestMessage(t, a, mb, inbox, "shared cleanup fixture", a.now().UTC(), true)
	if _, err := a.db.Exec(`UPDATE messages SET is_read=1 WHERE id=?`, sharedID); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.Router())
	admin := &testClient{t: t, server: server}
	if code := admin.do("POST", "/api/auth/login", map[string]string{"email": cfg.AdminEmail, "password": cfg.AdminPassword}, nil); code != 200 {
		t.Fatal(code)
	}
	token := createTestAPITokenWithScopes(t, admin, "restart-subnest", []string{"subnest:read"})
	client := &testClient{t: t, server: server, bearer: token}
	var grant subNestGrant
	if code := client.do("POST", "/api/open/v1/subnest/grants", map[string]any{"externalGrantId": "restart-fixture", "mailboxId": mb.ID, "folderIds": []string{inbox}, "windowMinutes": 30}, &grant); code != 201 {
		t.Fatal(code)
	}
	server.Close()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := newTestAppWithConfig(t, cfg)
	stopTestWorkers(restarted)
	server = httptest.NewServer(restarted.Router())
	defer server.Close()
	client = &testClient{t: t, server: server, bearer: token}
	base := "/api/open/v1/subnest/grants/" + grant.ID
	if code := client.do("GET", base+"/messages", nil, nil); code != 200 {
		t.Fatal("grant invalidated by restart", code)
	}
	restartedUser, _, err := restarted.userByEmail(context.Background(), cfg.AdminEmail)
	if err != nil {
		t.Fatal(err)
	}
	cleanupReq := httptest.NewRequest("POST", "/api/me/cleanup", strings.NewReader(`{"mailboxId":"`+mb.ID+`","target":"archive-read-inbox"}`)).WithContext(context.WithValue(context.Background(), userContextKey, restartedUser))
	cleanupResult := httptest.NewRecorder()
	restarted.handleMailCleanup(cleanupResult, cleanupReq)
	if cleanupResult.Code != 200 {
		t.Fatal(cleanupResult.Code)
	}
	var afterCleanup struct {
		Items []sharedInboxMessage `json:"items"`
	}
	if code := client.do("GET", base+"/messages", nil, &afterCleanup); code != 200 || sharedInboxItemsContain(afterCleanup.Items, sharedID) {
		t.Fatal("shared inbox retained archived message", code)
	}
	if code := client.do("GET", base+"/messages/"+sharedID, nil, nil); code != 404 {
		t.Fatal("shared detail bypassed cleaned scope", code)
	}
	if code := client.do("DELETE", base, nil, nil); code != 200 {
		t.Fatal(code)
	}
	if code := client.do("GET", base+"/messages", nil, nil); code != 403 {
		t.Fatal("revoked grant still readable", code)
	}
}
