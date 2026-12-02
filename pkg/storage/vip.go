package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
)

const RewardVIPDuration = "vip_duration"

var (
	ErrVIPRequired    = errors.New("VIP required")
	ErrBenefitInvalid = errors.New("invalid benefit code")
	ErrBenefitExpired = errors.New("expired benefit code")
	ErrBenefitRevoked = errors.New("revoked benefit code")
	ErrBenefitUsed    = errors.New("used benefit code")
	ErrVIPDuration    = errors.New("invalid VIP duration")
)

type VIPStatus struct {
	Active     bool  `json:"active"`
	ExpiresAt  int64 `json:"expires_at"`
	ServerTime int64 `json:"server_time"`
}

type VIPGrant struct {
	Before  int64 `json:"before"`
	After   int64 `json:"after"`
	Seconds int64 `json:"seconds"`
	applied bool
}

type BenefitCode struct {
	ID         string `json:"id"`
	Sequence   int64  `json:"sequence"`
	RewardType string `json:"reward_type"`
	Seconds    int64  `json:"seconds"`
	CreatedAt  int64  `json:"created_at"`
	ExpiresAt  int64  `json:"expires_at"`
	Revoked    bool   `json:"revoked"`
	Used       bool   `json:"used"`
	UsedBy     string `json:"used_by,omitempty"`
	Username   string `json:"username,omitempty"`
	UsedAt     int64  `json:"used_at,omitempty"`
}

type NewBenefitCode struct {
	BenefitCode
	Code string `json:"code"`
}

type BenefitRedemption struct {
	RewardType       string    `json:"reward_type"`
	Seconds          int64     `json:"seconds"`
	GrantedExpiresAt int64     `json:"granted_expires_at"`
	AlreadyRedeemed  bool      `json:"already_redeemed,omitempty"`
	VIP              VIPStatus `json:"vip"`
}

func addVIP(tx *sql.Tx) error {
	for _, statement := range []string{
		`CREATE TABLE vip_entitlements (
			user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			expires_at INTEGER NOT NULL
		)`,
		`CREATE TABLE vip_grants (
			source TEXT NOT NULL, source_id TEXT NOT NULL, user_id TEXT NOT NULL,
			seconds INTEGER NOT NULL, before_at INTEGER NOT NULL, after_at INTEGER NOT NULL,
			granted_at INTEGER NOT NULL, PRIMARY KEY(source, source_id)
		)`,
		`CREATE TABLE benefit_codes (
			sequence INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE, digest BLOB NOT NULL UNIQUE,
			reward_type TEXT NOT NULL, seconds INTEGER NOT NULL, created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL, revoked INTEGER NOT NULL DEFAULT 0,
			used INTEGER NOT NULL DEFAULT 0, used_by TEXT, used_at INTEGER
		)`,
		`CREATE INDEX benefit_codes_used_at ON benefit_codes(used_at) WHERE used_at IS NOT NULL`,
	} {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}

func VIPDuration(amount int64, unit string) (int64, error) {
	var multiplier int64
	switch unit {
	case "minutes":
		multiplier = 60
	case "hours":
		multiplier = 3600
	case "days":
		multiplier = 86400
	default:
		return 0, ErrVIPDuration
	}
	if amount <= 0 || amount > math.MaxInt64/1000/multiplier {
		return 0, ErrVIPDuration
	}
	return amount * multiplier, nil
}

func vipStatus(q interface{ QueryRow(string, ...any) *sql.Row }, userID string, now int64) (VIPStatus, error) {
	status := VIPStatus{ServerTime: now}
	err := q.QueryRow(`SELECT expires_at FROM vip_entitlements WHERE user_id = ?`, userID).Scan(&status.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	status.Active = now < status.ExpiresAt
	return status, mapErr(err)
}

func (s *sqlStore) VIP(userID string) (VIPStatus, error) {
	return vipStatus(s.db, userID, time.Now().UnixMilli())
}

func (s *sqlStore) ActiveVIPExpiries() (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT user_id, expires_at FROM vip_entitlements WHERE expires_at > ?`, time.Now().UnixMilli())
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	expiries := make(map[string]int64)
	for rows.Next() {
		var id string
		var expiresAt int64
		if err := rows.Scan(&id, &expiresAt); err != nil {
			return nil, mapErr(err)
		}
		expiries[id] = expiresAt
	}
	return expiries, mapErr(rows.Err())
}

func changeVIP(tx *sql.Tx, userID, source, sourceID string, seconds int64, revoke bool, now int64) (VIPGrant, error) {
	var grant VIPGrant
	var owner string
	err := tx.QueryRow(`SELECT user_id, seconds, before_at, after_at FROM vip_grants
		WHERE source = ? AND source_id = ?`, source, sourceID).Scan(&owner, &grant.Seconds, &grant.Before, &grant.After)
	if err == nil {
		if owner != userID {
			return VIPGrant{}, ErrBenefitUsed
		}
		if grant.Seconds != seconds {
			return VIPGrant{}, ErrConflict
		}
		return grant, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return grant, err
	}

	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM users WHERE id = ?`, userID).Scan(&exists); err != nil {
		return grant, err
	}
	status, err := vipStatus(tx, userID, now)
	if err != nil {
		return grant, err
	}
	grant = VIPGrant{Before: status.ExpiresAt, Seconds: seconds}
	if status.ExpiresAt > 0 && (revoke || !status.Active) {
		if err := downgradeChannels(tx, userID, now); err != nil {
			return grant, err
		}
	}
	if !revoke {
		base := max(now, status.ExpiresAt)
		if seconds <= 0 || seconds > (math.MaxInt64-base)/1000 {
			return VIPGrant{}, ErrVIPDuration
		}
		grant.After = base + seconds*1000
	}
	if _, err := tx.Exec(`INSERT INTO vip_entitlements(user_id, expires_at) VALUES (?, ?)
		ON CONFLICT(user_id) DO UPDATE SET expires_at = excluded.expires_at`, userID, grant.After); err != nil {
		return grant, err
	}
	_, err = tx.Exec(`INSERT INTO vip_grants VALUES (?, ?, ?, ?, ?, ?, ?)`,
		source, sourceID, userID, seconds, grant.Before, grant.After, now)
	grant.applied = err == nil
	return grant, err
}

func (s *sqlStore) ChangeVIP(userID, sourceID string, seconds int64, revoke bool, audit AuditEntry) (VIPGrant, error) {
	var grant VIPGrant
	if sourceID == "" || (revoke && seconds != 0) || (!revoke && seconds <= 0) {
		return grant, ErrVIPDuration
	}
	err := s.withTx(func(tx *sql.Tx) error {
		var err error
		grant, err = changeVIP(tx, userID, "admin", sourceID, seconds, revoke, time.Now().UnixMilli())
		if err != nil || !grant.applied {
			return err
		}
		audit.Action, audit.Target = "vip_grant", userID
		if revoke {
			audit.Action = "vip_revoke"
		}
		audit.Detail = map[string]string{
			"before":  strconv.FormatInt(grant.Before, 10),
			"after":   strconv.FormatInt(grant.After, 10),
			"seconds": strconv.FormatInt(grant.Seconds, 10),
		}
		return appendAudit(tx, audit)
	})
	return grant, err
}

func (s *sqlStore) CreateBenefitCodes(seconds, expiresAt int64, count int, audit AuditEntry) ([]NewBenefitCode, error) {
	if count < 1 || count > 100 {
		return nil, ErrVIPDuration
	}
	codes := make([]NewBenefitCode, 0, count)
	err := s.withTx(func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		if seconds <= 0 || seconds > (math.MaxInt64-now)/1000 || expiresAt < 0 || (expiresAt != 0 && expiresAt <= now) {
			return ErrVIPDuration
		}
		ids := make([]string, 0, count)
		for i := 0; i < count; i++ {
			var random [26]byte
			if _, err := rand.Read(random[:]); err != nil {
				return err
			}
			id := hex.EncodeToString(random[:10])
			ids = append(ids, id)
			code := hex.EncodeToString(random[10:])
			digest := sha256.Sum256([]byte(code))
			result, err := tx.Exec(`INSERT INTO benefit_codes
				(id, digest, reward_type, seconds, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
				id, digest[:], RewardVIPDuration, seconds, now, expiresAt)
			if err != nil {
				return err
			}
			sequence, err := result.LastInsertId()
			if err != nil {
				return err
			}
			codes = append(codes, NewBenefitCode{BenefitCode: BenefitCode{
				ID: id, Sequence: sequence, RewardType: RewardVIPDuration, Seconds: seconds, CreatedAt: now, ExpiresAt: expiresAt,
			}, Code: code})
		}
		audit.Action = "benefit_codes_create"
		audit.Detail = map[string]string{
			"ids": strings.Join(ids, ","), "count": strconv.Itoa(len(ids)),
			"seconds": strconv.FormatInt(seconds, 10), "expires_at": strconv.FormatInt(expiresAt, 10),
		}
		return appendAudit(tx, audit)
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

func (s *sqlStore) BenefitCodes(before int64, limit int) ([]BenefitCode, error) {
	rows, err := s.db.Query(`SELECT b.id, b.sequence, b.reward_type, b.seconds, b.created_at,
		b.expires_at, b.revoked, b.used, COALESCE(b.used_by, ''), COALESCE(u.username, ''),
		COALESCE(b.used_at, 0)
		FROM benefit_codes b LEFT JOIN users u ON u.id = b.used_by
		WHERE (? = 0 OR b.sequence < ?) ORDER BY b.sequence DESC LIMIT ?`, before, before, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	codes := []BenefitCode{}
	for rows.Next() {
		var b BenefitCode
		if err := rows.Scan(&b.ID, &b.Sequence, &b.RewardType, &b.Seconds, &b.CreatedAt, &b.ExpiresAt,
			&b.Revoked, &b.Used, &b.UsedBy, &b.Username, &b.UsedAt); err != nil {
			return nil, mapErr(err)
		}
		codes = append(codes, b)
	}
	return codes, mapErr(rows.Err())
}

func (s *sqlStore) RevokeBenefitCode(id string, audit AuditEntry) error {
	return s.withTx(func(tx *sql.Tx) error {
		result, err := tx.Exec(`UPDATE benefit_codes SET revoked = 1 WHERE id = ? AND used = 0 AND revoked = 0`, id)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		audit.Action, audit.Target = "benefit_code_revoke", id
		return appendAudit(tx, audit)
	})
}

func benefitDetailsFilter(ids []string, from, to int64) (string, []any, error) {
	if len(ids) > 100 || (len(ids) == 0 && (from <= 0 || to <= from)) || (len(ids) > 0 && (from != 0 || to != 0)) {
		return "", nil, ErrBenefitInvalid
	}
	const where = ` WHERE used = 1 AND used_at IS NOT NULL AND `
	if len(ids) == 0 {
		return where + "used_at >= ? AND used_at < ?", []any{from, to}, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		if len(id) != 20 {
			return "", nil, ErrBenefitInvalid
		}
		if _, err := hex.DecodeString(id); err != nil {
			return "", nil, ErrBenefitInvalid
		}
		args[i] = id
	}
	return where + "id IN (" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")", args, nil
}

func (s *sqlStore) CountBenefitDetails(ids []string, from, to int64) (int64, error) {
	filter, args, err := benefitDetailsFilter(ids, from, to)
	if err != nil {
		return 0, err
	}
	var count int64
	err = s.db.QueryRow("SELECT count(*) FROM benefit_codes"+filter, args...).Scan(&count)
	return count, mapErr(err)
}

func (s *sqlStore) ClearBenefitDetails(ids []string, from, to int64, audit AuditEntry) (int64, error) {
	filter, args, err := benefitDetailsFilter(ids, from, to)
	if err != nil {
		return 0, err
	}
	var count int64
	err = s.withTx(func(tx *sql.Tx) error {
		result, err := tx.Exec("UPDATE benefit_codes SET used_by = NULL, used_at = NULL"+filter, args...)
		if err != nil {
			return err
		}
		count, err = result.RowsAffected()
		if err != nil {
			return err
		}
		audit.Action = "benefit_details_clear"
		audit.Detail = map[string]string{
			"count": strconv.FormatInt(count, 10), "ids": strings.Join(ids, ","),
			"from": strconv.FormatInt(from, 10), "to": strconv.FormatInt(to, 10),
		}
		return appendAudit(tx, audit)
	})
	return count, err
}

func (s *sqlStore) RedeemBenefitCode(userID, code string) (BenefitRedemption, error) {
	var redeemed BenefitRedemption
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) != 32 {
		return redeemed, ErrBenefitInvalid
	}
	digest := sha256.Sum256([]byte(code))
	err := s.withTx(func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		var b BenefitCode
		err := tx.QueryRow(`SELECT id, reward_type, seconds, expires_at, revoked, used
			FROM benefit_codes WHERE digest = ?`, digest[:]).Scan(&b.ID, &b.RewardType, &b.Seconds, &b.ExpiresAt, &b.Revoked, &b.Used)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrBenefitInvalid
		}
		if err != nil {
			return err
		}
		if b.Used {
			var owner string
			if err := tx.QueryRow(`SELECT user_id, seconds, after_at FROM vip_grants
				WHERE source = 'benefit_code' AND source_id = ?`, b.ID).
				Scan(&owner, &redeemed.Seconds, &redeemed.GrantedExpiresAt); err != nil {
				return err
			}
			if owner != userID {
				return ErrBenefitUsed
			}
			redeemed.AlreadyRedeemed = true
		} else {
			if b.Revoked {
				return ErrBenefitRevoked
			}
			if b.ExpiresAt != 0 && b.ExpiresAt <= now {
				return ErrBenefitExpired
			}
			result, err := tx.Exec(`UPDATE benefit_codes SET used = 1, used_by = ?, used_at = ?
				WHERE id = ? AND used = 0 AND revoked = 0 AND (expires_at = 0 OR expires_at > ?)`, userID, now, b.ID, now)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrBenefitUsed
			}
			switch b.RewardType {
			case RewardVIPDuration:
				grant, err := changeVIP(tx, userID, "benefit_code", b.ID, b.Seconds, false, now)
				if err != nil {
					return err
				}
				redeemed.Seconds, redeemed.GrantedExpiresAt = grant.Seconds, grant.After
			default:
				return ErrBenefitInvalid
			}
		}
		redeemed.RewardType = b.RewardType
		redeemed.VIP, err = vipStatus(tx, userID, now)
		return err
	})
	if err != nil {
		return BenefitRedemption{}, err
	}
	return redeemed, nil
}
