package storage

import (
	"database/sql"
	"errors"
	"time"
)

type CaretTrialStatus struct {
	Effect     string
	ExpiresAt  int64
	ServerTime int64
	Revision   int64
	ResetAt    int64
	Available  bool
}

func addCaretTrials(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE caret_trials (
		user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		day TEXT NOT NULL, effect TEXT NOT NULL, expires_at INTEGER NOT NULL, revision INTEGER NOT NULL
	)`)
	return err
}

// CaretTrial reads, starts, or ends the account's trial. Keeping today's choice
// after expiry makes a retry or a simultaneous request unable to extend it.
func (s *sqlStore) CaretTrial(userID, effect string) (CaretTrialStatus, error) {
	return s.caretTrial(userID, effect, time.Now)
}

func (s *sqlStore) caretTrial(userID, effect string, clock func() time.Time) (CaretTrialStatus, error) {
	var status CaretTrialStatus
	err := s.withTx(func(tx *sql.Tx) error {
		now := clock().UTC()
		today := now.Format(time.DateOnly)
		status.ServerTime = now.UnixMilli()
		var day string
		err := tx.QueryRow(`SELECT day, effect, expires_at, revision FROM caret_trials WHERE user_id = ?`, userID).
			Scan(&day, &status.Effect, &status.ExpiresAt, &status.Revision)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if claimed, err := time.Parse(time.DateOnly, day); err == nil {
			status.ResetAt = claimed.AddDate(0, 0, 1).UnixMilli()
		}
		vip, err := vipStatus(tx, userID, status.ServerTime)
		if err != nil {
			return err
		}
		active := status.ExpiresAt > status.ServerTime
		status.Available = !vip.Active && !active && day < today
		switch {
		case effect == "":
			return nil
		case effect == "none" && active:
			status.ExpiresAt = status.ServerTime
			status.Available = !vip.Active && day < today
		case effect != "none" && status.Available:
			day, status.Effect = today, effect
			status.ExpiresAt = now.Add(5 * time.Minute).UnixMilli()
			midnight := now.Truncate(24 * time.Hour)
			status.ResetAt = midnight.Add(24 * time.Hour).UnixMilli()
			status.Available = false
		default:
			return nil
		}
		status.Revision++
		_, err = tx.Exec(`INSERT INTO caret_trials(user_id, day, effect, expires_at, revision) VALUES(?, ?, ?, ?, ?)
			ON CONFLICT(user_id) DO UPDATE SET day = excluded.day, effect = excluded.effect,
				expires_at = excluded.expires_at, revision = excluded.revision`,
			userID, day, status.Effect, status.ExpiresAt, status.Revision)
		return err
	})
	return status, err
}
