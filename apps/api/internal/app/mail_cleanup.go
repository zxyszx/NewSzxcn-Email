package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Keep the database row when a source file cannot be removed; otherwise the
// Maildir importer would recreate a message reported as permanently deleted.
func (a *App) deleteCleanupMessage(ctx context.Context, mailboxID, folderID, id string) error {
	var raw string
	if err := a.db.QueryRowContext(ctx, `SELECT raw_path FROM messages WHERE id=? AND mailbox_id=? AND folder_id=?`, id, mailboxID, folderID).Scan(&raw); err != nil {
		return err
	}
	attachmentRoot := filepath.Join(a.config().DataDir, "attachments", id)
	if filepath.Base(id) != id || id == "." || id == ".." {
		return errors.New("invalid message id")
	}
	paths := []string{}
	if raw != "" {
		ok, err := a.pathIsUnderMaildirRoot(raw)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("message source is outside configured Maildir")
		}
		paths = append(paths, raw)
	}
	rows, err := a.db.QueryContext(ctx, `SELECT storage_path FROM attachments WHERE message_id=?`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			rows.Close()
			return err
		}
		if path != "" {
			rel, err := filepath.Rel(attachmentRoot, path)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				rows.Close()
				return errors.New("attachment is outside message storage")
			}
		}
		paths = append(paths, path)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.RemoveAll(attachmentRoot); err != nil {
		return err
	}
	if _, err := a.db.ExecContext(ctx, `DELETE FROM messages WHERE id=? AND mailbox_id=? AND folder_id=?`, id, mailboxID, folderID); err != nil {
		return err
	}
	_, err = a.bumpFolderModSeq(ctx, folderID)
	return err
}
