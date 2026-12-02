package storage

import (
	"database/sql"
	"errors"
	"strconv"
)

const (
	DefaultAttachmentRetentionHours       = 24
	MaxAttachmentRetentionHours           = 720
	attachmentDayMillis             int64 = 86400000
)

func AttachmentDay(now int64) int64 { return now / attachmentDayMillis }

func AttachmentQuotaReset(now int64) int64 { return (AttachmentDay(now) + 1) * attachmentDayMillis }

type attachmentReader interface {
	QueryRow(string, ...any) *sql.Row
}

func attachmentUsage(reader attachmentReader, userID string, day int64) (int64, error) {
	var used int64
	err := reader.QueryRow(`SELECT COALESCE((SELECT bytes FROM attachment_daily_usage WHERE day = ? AND user_id = ?), 0)`,
		day, userID).Scan(&used)
	return used, mapErr(err)
}

func (s *sqlStore) AttachmentUsage(userID string, day int64) (int64, error) {
	return attachmentUsage(s.db, userID, day)
}

func attachmentRetentionHours(reader attachmentReader) (int, error) {
	var hours int
	err := reader.QueryRow(`SELECT retention_hours FROM attachment_policy WHERE id = 1`).Scan(&hours)
	return hours, mapErr(err)
}

func (s *sqlStore) AttachmentRetentionHours() (int, error) {
	return attachmentRetentionHours(s.db)
}

func (s *sqlStore) SetAttachmentRetentionHours(hours int, audit AuditEntry) error {
	if hours < 1 || hours > MaxAttachmentRetentionHours {
		return errors.New("storage: invalid attachment retention hours")
	}
	return s.withTx(func(tx *sql.Tx) error {
		before, err := attachmentRetentionHours(tx)
		if err != nil || before == hours {
			return err
		}
		if _, err := tx.Exec(`UPDATE attachment_policy SET retention_hours = ? WHERE id = 1`, hours); err != nil {
			return err
		}
		audit.Action = "attachment_retention_update"
		audit.Detail = map[string]string{"before_hours": strconv.Itoa(before), "after_hours": strconv.Itoa(hours)}
		return appendAudit(tx, audit)
	})
}

func (s *sqlStore) PurgeExpiredAttachments(now int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE message_attachments SET data = X'', purged = 1
			WHERE purged = 0 AND expires_at <= ?`, now); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM attachment_daily_usage WHERE day < ?`, AttachmentDay(now))
		return err
	})
}
