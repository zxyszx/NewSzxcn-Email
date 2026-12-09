package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanupDeletesFilesAndKeepsOtherFolders(t *testing.T) {
	a := newTestApp(t)
	stopTestWorkers(a)
	ctx := context.Background()
	_, mb := defaultAdminUserAndMailbox(t, a)
	root := t.TempDir()
	a.updateConfig(func(c *Config) { c.MaildirRoot = root })
	trash, _ := a.ensureFolder(ctx, mb.ID, "Trash")
	inbox, _ := a.ensureFolder(ctx, mb.ID, "Inbox")
	var trashID, inboxID string
	for i, folder := range []string{trash, inbox} {
		id, err := a.insertMessage(ctx, storedMessage{MailboxID: mb.ID, FolderID: folder, MessageUID: newID("uid"), MessageID: newID("msg"), Subject: "cleanup", From: "sender@example.test", To: []string{mb.Address}, SentAt: a.now(), ReceivedAt: a.now()}, []AttachmentInput{{Filename: "test.txt", ContentType: "text/plain", ContentBase64: base64.StdEncoding.EncodeToString([]byte("fixture"))}})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			trashID = id
		} else {
			inboxID = id
		}
	}
	raw := filepath.Join(root, "fixture.eml")
	if err := os.WriteFile(raw, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`UPDATE messages SET raw_path=? WHERE id=?`, raw, trashID); err != nil {
		t.Fatal(err)
	}
	var attachmentPath string
	if err := a.db.QueryRow(`SELECT storage_path FROM attachments WHERE message_id=?`, trashID).Scan(&attachmentPath); err != nil {
		t.Fatal(err)
	}
	n, err := a.deleteMessagesInFolder(ctx, mb.ID, "Trash")
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	for _, p := range []string{raw, attachmentPath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("file left behind", p, err)
		}
	}
	var count int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE id=?`, inboxID).Scan(&count); err != nil || count != 1 {
		t.Fatal("other folder affected", count, err)
	}
	n, err = a.deleteMessagesInFolder(ctx, mb.ID, "Trash")
	if err != nil || n != 0 {
		t.Fatal("repeat cleanup not idempotent", n, err)
	}
}
func TestCleanupReportsFileDeletionFailure(t *testing.T) {
	a := newTestApp(t)
	stopTestWorkers(a)
	ctx := context.Background()
	_, mb := defaultAdminUserAndMailbox(t, a)
	root := t.TempDir()
	a.updateConfig(func(c *Config) { c.MaildirRoot = root })
	folder, _ := a.ensureFolder(ctx, mb.ID, "Spam")
	id, err := a.insertMessage(ctx, storedMessage{MailboxID: mb.ID, FolderID: folder, MessageUID: newID("uid"), From: "sender@example.test", To: []string{mb.Address}, SentAt: a.now(), ReceivedAt: a.now()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "nonempty")
	os.Mkdir(path, 0700)
	os.WriteFile(filepath.Join(path, "keep"), []byte("keep"), 0600)
	a.db.Exec(`UPDATE messages SET raw_path=? WHERE id=?`, path, id)
	n, err := a.deleteMessagesInFolder(ctx, mb.ID, "Spam")
	if err == nil || n != 0 {
		t.Fatal("failed deletion reported success", n, err)
	}
	var count int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE id=?`, id).Scan(&count); err != nil || count != 1 {
		t.Fatal("failed message removed", count, err)
	}
}
func TestCleanupRequiresExplicitMailbox(t *testing.T) {
	a := newTestApp(t)
	stopTestWorkers(a)
	for _, body := range []string{`{"target":"empty-trash"}`} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/me/cleanup", strings.NewReader(body))
		a.handleMailCleanup(w, r)
		if w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
}
func TestCleanupArchivesOnlyReadInbox(t *testing.T) {
	a := newTestApp(t)
	stopTestWorkers(a)
	a.updateConfig(func(c *Config) { c.MaildirRoot = t.TempDir() })
	ctx := context.Background()
	_, mb := defaultAdminUserAndMailbox(t, a)
	inbox, _ := a.ensureFolder(ctx, mb.ID, "Inbox")
	archive, _ := a.ensureFolder(ctx, mb.ID, "Archive")
	for _, read := range []bool{true, false} {
		_, err := a.insertMessage(ctx, storedMessage{MailboxID: mb.ID, FolderID: inbox, MessageUID: newID("uid"), From: "sender@example.test", To: []string{mb.Address}, SentAt: a.now(), ReceivedAt: a.now(), IsRead: read}, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	var unreadBefore int
	a.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE folder_id=? AND is_read=0`, inbox).Scan(&unreadBefore)
	n, err := a.archiveReadInbox(ctx, mb.ID)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	var unread, archived int
	a.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE folder_id=? AND is_read=0`, inbox).Scan(&unread)
	a.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE folder_id=? AND is_read=1`, archive).Scan(&archived)
	if unread != unreadBefore || archived != 1 {
		t.Fatal(unread, archived)
	}
}

func TestCleanupAllOnlyOwnActiveMailboxes(t *testing.T) {
	a := newTestApp(t)
	stopTestWorkers(a)
	ctx := context.Background()
	u, m := defaultAdminUserAndMailbox(t, a)
	_, err := a.db.Exec(`INSERT INTO users(id,login_name,email,display_name,role,password_hash,created_at,updated_at) SELECT 'other-user','other@example.test','other@example.test','other','user',password_hash,created_at,updated_at FROM users WHERE id=?`, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{m.ID, "own-second", "other-mailbox", "disabled-mailbox"}
	for i, id := range ids[1:] {
		owner, status := u.ID, "active"
		if i == 1 {
			owner = "other-user"
		}
		if i == 2 {
			status = "disabled"
		}
		_, err := a.db.Exec(`INSERT INTO mailboxes(id,user_id,domain_id,local_part,address,display_name,password_hash,status,created_at,updated_at) SELECT ?,?,domain_id,?,?,display_name,password_hash,?,created_at,updated_at FROM mailboxes WHERE id=?`, id, owner, id, id+"@lanqin.local", status, m.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range ids {
		folder, err := a.ensureFolder(ctx, id, "Trash")
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.insertMessage(ctx, storedMessage{MailboxID: id, FolderID: folder, MessageUID: newID("uid"), From: "sender@example.test", To: []string{m.Address}, SentAt: a.now(), ReceivedAt: a.now()}, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	statsReq := httptest.NewRequest("GET", "/api/me/stats?mailboxId=all&activeOnly=true", nil).WithContext(context.WithValue(ctx, userContextKey, u))
	statsResponse := httptest.NewRecorder()
	a.handleMailStats(statsResponse, statsReq)
	var stats MailStats
	if err := json.Unmarshal(statsResponse.Body.Bytes(), &stats); err != nil || statsResponse.Code != 200 {
		t.Fatal(statsResponse.Code, err)
	}
	var trashCount int64
	for _, folder := range stats.ByFolder {
		if folder.Role == "trash" {
			trashCount += folder.Count
		}
	}
	if trashCount != 2 {
		t.Fatal("cleanup stats include another owner or disabled mailbox", trashCount)
	}
	r := httptest.NewRequest("POST", "/api/me/cleanup", strings.NewReader(`{"mailboxId":"all","target":"empty-trash"}`)).WithContext(context.WithValue(ctx, userContextKey, u))
	w := httptest.NewRecorder()
	a.handleMailCleanup(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"affected":2`) {
		t.Fatal(w.Code, w.Body.String())
	}
	for i, id := range ids {
		var count int
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM messages m JOIN folders f ON f.id=m.folder_id WHERE m.mailbox_id=? AND f.role='trash'`, id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		want := 0
		if i >= 2 {
			want = 1
		}
		if count != want {
			t.Fatalf("mailbox %s count=%d want=%d", id, count, want)
		}
	}
}
