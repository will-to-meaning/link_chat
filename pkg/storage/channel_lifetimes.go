package storage

import (
	"database/sql"
	"errors"
	"time"
)

var (
	ErrChannelPermanentQuota = errors.New("permanent channel quota reached")
	ErrChannelDailyQuota     = errors.New("daily temporary channel quota reached")
	ErrChannelLifetime       = errors.New("invalid channel lifetime")
	ErrChannelRestoreVIP     = errors.New("restoring a permanent channel requires VIP")
)

const (
	channelDay            = int64(24 * time.Hour / time.Millisecond)
	channelTemporaryLimit = 10
	maxChannelDays        = 7
)

func addChannelLifetimes(tx *sql.Tx) error {
	for _, query := range []string{
		`ALTER TABLE conversations ADD COLUMN temporary_since INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE conversations ADD COLUMN expires_at INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE conversations ADD COLUMN lifetime_pending INTEGER NOT NULL DEFAULT 0`,
		`CREATE INDEX channel_permanent_owner ON conversations(created_by, visibility, created_at, id)
			WHERE kind = 'channel' AND expires_at = 0`,
		`CREATE INDEX channel_expiration ON conversations(expires_at) WHERE kind = 'channel' AND expires_at > 0`,
		`CREATE INDEX channel_lifetime_pending ON conversations(id) WHERE lifetime_pending = 1`,
		`CREATE TABLE channel_daily_usage (
			user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			day INTEGER NOT NULL,
			count INTEGER NOT NULL
		)`,
	} {
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	return nil
}

func permanentChannelLimit(visibility string, vip bool) int {
	if visibility == "private" {
		if vip {
			return 10
		}
		return 5
	}
	if vip {
		return 3
	}
	return 1
}

func checkPermanentChannelQuota(tx *sql.Tx, c Conversation, vip bool) error {
	var count int
	err := tx.QueryRow(`SELECT count(*) FROM conversations WHERE kind = 'channel'
		AND expires_at = 0 AND created_by = ? AND visibility = ? AND id <> ?`,
		c.CreatedBy, c.Visibility, c.ID).Scan(&count)
	if err == nil && count >= permanentChannelLimit(c.Visibility, vip) {
		return ErrChannelPermanentQuota
	}
	return err
}

func (s *sqlStore) CreateChannel(c Conversation, days int) (Conversation, error) {
	if days < 0 || days > maxChannelDays {
		return Conversation{}, ErrChannelLifetime
	}
	err := s.withTx(func(tx *sql.Tx) error {
		now := Now()
		c.CreatedAt = now
		if days > 0 {
			c.TemporarySince, c.ExpiresAt = now, now+int64(days)*channelDay
		}
		if err := createConversation(tx, c); err != nil {
			return err
		}
		if days == 0 {
			status, err := vipStatus(tx, c.CreatedBy, now)
			if err != nil {
				return err
			}
			if err := checkPermanentChannelQuota(tx, c, status.Active); err != nil {
				return err
			}
		} else {
			res, err := tx.Exec(`INSERT INTO channel_daily_usage VALUES (?, ?, 1)
				ON CONFLICT(user_id) DO UPDATE SET day = excluded.day,
				count = CASE WHEN day = excluded.day THEN count + 1 ELSE 1 END
				WHERE day <> excluded.day OR count < ?`, c.CreatedBy, now/channelDay, channelTemporaryLimit)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 0 {
				return ErrChannelDailyQuota
			}
		}
		return nil
	})
	return c, err
}

// EditChannel reads the current lifetime inside the write transaction so that
// a concurrent VIP change cannot be undone by a metadata-only edit.
func (s *sqlStore) EditChannel(c Conversation, days *int) (Conversation, error) {
	err := s.withTx(func(tx *sql.Tx) error {
		now := Now()
		status, err := vipStatus(tx, c.CreatedBy, now)
		if err != nil {
			return err
		}
		if !status.Active && status.ExpiresAt > 0 {
			if err := downgradeChannels(tx, c.CreatedBy, now); err != nil {
				return err
			}
		}
		current, err := scanConversation(tx.QueryRow(`SELECT `+convCols+` FROM conversations
			WHERE id = ? AND kind = 'channel' AND created_by = ? AND (expires_at = 0 OR expires_at > ?)`, c.ID, c.CreatedBy, now))
		if err != nil {
			return err
		}
		wasTemporary := current.ExpiresAt > 0
		visibilityChanged := current.Visibility != c.Visibility
		current.Name, current.Topic, current.Visibility = c.Name, c.Topic, c.Visibility
		if days != nil {
			switch {
			case !wasTemporary || *days < 0 || *days > maxChannelDays:
				return ErrChannelLifetime
			case *days == 0:
				if !status.Active {
					return ErrChannelRestoreVIP
				}
				current.TemporarySince, current.ExpiresAt = 0, 0
			default:
				current.ExpiresAt = current.TemporarySince + int64(*days)*channelDay
				if current.ExpiresAt <= now {
					return ErrChannelLifetime
				}
			}
		}
		if current.ExpiresAt == 0 && (wasTemporary || visibilityChanged) {
			if err := checkPermanentChannelQuota(tx, current, status.Active); err != nil {
				return err
			}
		}
		c = current
		_, err = tx.Exec(`UPDATE conversations SET name = ?, name_key = ?, topic = ?, visibility = ?,
			temporary_since = ?, expires_at = ?, lifetime_pending = 0 WHERE id = ?`,
			c.Name, nameKey(c.Name), c.Topic, c.Visibility, c.TemporarySince, c.ExpiresAt, c.ID)
		return mapErr(err)
	})
	return c, err
}

// Passing an owner limits the reconciliation to a single entitlement change.
// Otherwise, the sweep handles elapsed entitlements. Explicit revocation
// downgrades channels while changing the entitlement.
func downgradeChannels(tx *sql.Tx, owner string, now int64) error {
	scope := `EXISTS (
		SELECT 1 FROM vip_entitlements v
		WHERE v.user_id = c.created_by AND v.expires_at > 0 AND v.expires_at <= ?)`
	args := []any{now}
	if owner != "" {
		scope = `c.created_by = ?`
		args = []any{owner}
	}
	args = append(args, permanentChannelLimit("private", false), permanentChannelLimit("public", false),
		now, now+maxChannelDays*channelDay)
	_, err := tx.Exec(`WITH ranked AS (
		SELECT c.id, c.visibility, row_number() OVER (
			PARTITION BY c.created_by, c.visibility ORDER BY c.created_at, c.rowid) AS position
		FROM conversations c WHERE c.kind = 'channel' AND c.expires_at = 0 AND `+scope+`
	), excess AS (
		SELECT id FROM ranked WHERE position > CASE WHEN visibility = 'private' THEN ? ELSE ? END
	)
	UPDATE conversations SET temporary_since = ?, expires_at = ?, lifetime_pending = 1
	WHERE id IN (SELECT id FROM excess)`, args...)
	return err
}

func (s *sqlStore) ReconcileChannelLifetimes() (changed, expired []Conversation, err error) {
	err = s.withTx(func(tx *sql.Tx) error {
		now := Now()
		if err := downgradeChannels(tx, "", now); err != nil {
			return err
		}
		changed, err = queryLifetimeChannels(tx, `lifetime_pending = 1 AND expires_at > ?`, now)
		if err != nil {
			return err
		}
		expired, err = queryLifetimeChannels(tx, `kind = 'channel' AND expires_at > 0 AND expires_at <= ?`, now)
		if err != nil || len(changed) == 0 {
			return err
		}
		_, err = tx.Exec(`UPDATE conversations SET lifetime_pending = 0 WHERE lifetime_pending = 1 AND expires_at > ?`, now)
		return err
	})
	return changed, expired, err
}

func queryLifetimeChannels(tx *sql.Tx, filter string, now int64) ([]Conversation, error) {
	rows, err := tx.Query(`SELECT `+convCols+` FROM conversations WHERE `+filter, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var channels []Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		channels = append(channels, c)
	}
	return channels, rows.Err()
}
