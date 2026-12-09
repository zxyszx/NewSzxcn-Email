package app

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"
)

type failingIMAPFactory struct{ calls int }

func (f *failingIMAPFactory) openExternalIMAPClient(context.Context, externalIMAPAccountRecord) (externalIMAPClient, error) {
	f.calls++
	return nil, errors.New("test failure")
}
func TestExternalIMAPWorkerReleasesDatabase(t *testing.T) {
	a := newTestApp(t)
	stopTestWorkers(a)
	u, m := defaultAdminUserAndMailbox(t, a)
	a.updateConfig(func(c *Config) { c.ExternalIMAPEnabled = true })
	now := a.now().UTC().Format(time.RFC3339Nano)
	for _, id := range []string{"fixture1", "fixture2"} {
		_, err := a.db.Exec(`INSERT INTO external_imap_accounts(id,user_id,mailbox_id,name,host,port,tls_mode,username,password_ciphertext,storage_mode,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, id, u.ID, m.ID, "fixture", "imap.example.test", 993, "tls", "fixture", "unused", "local", now, now)
		if err != nil {
			t.Fatal(err)
		}
	}
	f := &failingIMAPFactory{}
	a.externalIMAP = f
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	a.syncDueExternalIMAPAccounts(ctx)
	if ctx.Err() != nil || f.calls != 2 {
		t.Fatalf("database connection blocked: context=%v calls=%d", ctx.Err(), f.calls)
	}
}
func TestOpenAPISendListReleasesDatabase(t *testing.T) {
	a := newTestApp(t)
	stopTestWorkers(a)
	u, m := defaultAdminUserAndMailbox(t, a)
	now := a.now().UTC().Format(time.RFC3339Nano)
	_, err := a.db.Exec(`INSERT INTO send_queue(id,user_id,mailbox_id,source,mail_from,header_from,recipients_json,mime_base64,status,next_attempt_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, "fixture", u.ID, m.ID, sendSourceWebmail, m.Address, m.Address, `["recipient@example.test"]`, "", sendQueueStatusDelivered, now, now, now)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req := httptest.NewRequest("GET", "/api/open/v1/sends", nil).WithContext(context.WithValue(ctx, userContextKey, u))
	w := httptest.NewRecorder()
	a.handleOpenAPIListSends(w, req)
	if ctx.Err() != nil || w.Code != 200 {
		t.Fatalf("delivery lookup blocked: context=%v status=%d", ctx.Err(), w.Code)
	}
}
