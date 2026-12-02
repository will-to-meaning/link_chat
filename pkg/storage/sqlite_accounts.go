package storage

import (
	"context"
	"database/sql"
	"sort"
)

// ---------- users ----------

const userCols = `id, username, username_key, password_hash, created_at,
	security_question, security_answer_hash, perms, super`

func scanUser(r rowScanner) (User, error) {
	var u User
	var perms string
	var super int
	err := r.Scan(&u.ID, &u.Username, &u.UsernameKey, &u.PasswordHash, &u.CreatedAt,
		&u.SecurityQuestion, &u.SecurityAnswerHash, &perms, &super)
	if err != nil {
		return User{}, mapErr(err)
	}
	u.Perms = decodeList(perms)
	u.Super = super != 0
	return u, nil
}

func (s *sqlStore) CreateUser(u User) error {
	return insertUser(s.db, u)
}

func insertUser(db interface {
	Exec(string, ...any) (sql.Result, error)
}, u User) error {
	u.UsernameKey = nameKey(u.Username)
	_, err := db.Exec(`INSERT INTO users (`+userCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.UsernameKey, u.PasswordHash, u.CreatedAt,
		u.SecurityQuestion, u.SecurityAnswerHash, encodeList(u.Perms), boolInt(u.Super))
	return mapErr(err)
}

func (s *sqlStore) UserByUsernameKey(key string) (User, error) {
	return scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE username_key = ?`, nameKey(key)))
}

func (s *sqlStore) UserByID(id string) (User, error) {
	return scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *sqlStore) ListUsers() ([]User, error) {
	return collectUsers(s.db.Query(`SELECT ` + userCols + ` FROM users ORDER BY username`))
}

func (s *sqlStore) ListUsersPage(search, after string, limit int) ([]User, string, error) {
	if limit <= 0 {
		limit = 50
	}
	users, err := collectUsers(s.db.Query(`SELECT `+userCols+` FROM users
		WHERE username_key > ? AND instr(username_key, ?) > 0
		ORDER BY username_key LIMIT ?`, after, search, limit+1))
	if err != nil || len(users) <= limit {
		return users, "", err
	}
	return users[:limit], users[limit-1].UsernameKey, nil
}

func (s *sqlStore) ListUserDirectory(ctx context.Context, search string, page int64, limit int) ([]User, int64, int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, 0, mapErr(err)
	}
	defer tx.Rollback()
	const predicate = ` WHERE instr(username_key, ?) > 0`
	var count int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users`+predicate, search).Scan(&count); err != nil {
		return nil, 0, 0, mapErr(err)
	}
	last := max(1, (count+int64(limit)-1)/int64(limit))
	page = min(last, max(1, page))
	users, err := collectUsers(tx.QueryContext(ctx, `SELECT `+userCols+` FROM users`+predicate+
		` ORDER BY username_key LIMIT ? OFFSET ?`, search, limit, (page-1)*int64(limit)))
	return users, page, last, err
}

func collectUsers(rows *sql.Rows, err error) ([]User, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	list := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, mapErr(rows.Err())
}

// execOne runs a single-row update and reports ErrNotFound when no row matched.
func (s *sqlStore) execOne(query string, args ...any) error {
	res, err := s.db.Exec(query, args...)
	if err != nil {
		return mapErr(err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return mapErr(err)
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *sqlStore) UpdateUserPasswordHash(userID, hash string) error {
	return s.execOne(`UPDATE users SET password_hash = ? WHERE id = ?`, hash, userID)
}

// UpdateUserCredentials writes the password hash and the recovery material in
// one statement, so a reset cannot leave an account with a new password and a
// stale answer hash.
func (s *sqlStore) UpdateUserCredentials(userID, passwordHash, question, answerHash string) error {
	return s.execOne(`UPDATE users SET password_hash = ?, security_question = ?, security_answer_hash = ? WHERE id = ?`,
		passwordHash, question, answerHash, userID)
}

func (s *sqlStore) SetUserPerms(userID string, perms []string) error {
	sorted := append([]string(nil), perms...)
	sort.Strings(sorted)
	return s.execOne(`UPDATE users SET perms = ? WHERE id = ?`, encodeList(sorted), userID)
}

func (s *sqlStore) SetUserSuper(userID string, super bool) error {
	return s.execOne(`UPDATE users SET super = ? WHERE id = ?`, boolInt(super), userID)
}

// ---------- tokens ----------

const tokenCols = `hash, user_id, created_at, expires_at, purpose, remote, device, last_seen_at, client_version`

func scanToken(r rowScanner) (Token, error) {
	var t Token
	err := r.Scan(&t.Hash, &t.UserID, &t.CreatedAt, &t.ExpiresAt, &t.Purpose,
		&t.Remote, &t.Device, &t.LastSeenAt, &t.ClientVersion)
	return t, mapErr(err)
}

// SaveToken inserts or replaces the token with the same hash.
func (s *sqlStore) SaveToken(t Token) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO tokens (`+tokenCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.Hash, t.UserID, t.CreatedAt, t.ExpiresAt, t.Purpose, t.Remote, t.Device, t.LastSeenAt, t.ClientVersion)
	return mapErr(err)
}

// ReplaceChatSession installs the new session and revokes prior chat tokens
// together. A failed insert rolls back the revocation.
func (s *sqlStore) ReplaceChatSession(t Token) error {
	return s.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM tokens WHERE user_id = ? AND purpose IN ('', ?)`, t.UserID, PurposeSession); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO tokens (`+tokenCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.Hash, t.UserID, t.CreatedAt, t.ExpiresAt, PurposeSession, t.Remote, t.Device, t.LastSeenAt, t.ClientVersion)
		return err
	})
}

func (s *sqlStore) TokenByHash(hash string) (Token, error) {
	return scanToken(s.db.QueryRow(`SELECT `+tokenCols+` FROM tokens WHERE hash = ?`, hash))
}

// ResetPasswordWithToken consumes a still-valid reset token, updates the
// password and revokes the user's chat sessions in one transaction.
func (s *sqlStore) ResetPasswordWithToken(hash, userID, passwordHash string, now int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		t, err := scanToken(tx.QueryRow(`SELECT `+tokenCols+` FROM tokens WHERE hash = ? AND user_id = ? AND purpose = ?`,
			hash, userID, PurposeReset))
		if err != nil {
			return err
		}
		if now > t.ExpiresAt {
			return ErrTokenExpired
		}
		res, err := tx.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, userID)
		if err != nil {
			return err
		}
		if count, err := res.RowsAffected(); err != nil {
			return err
		} else if count == 0 {
			return ErrNotFound
		}
		_, err = tx.Exec(`DELETE FROM tokens WHERE user_id = ? AND (hash = ? OR purpose IN ('', ?))`,
			userID, hash, PurposeSession)
		return err
	})
}

func (s *sqlStore) DeleteToken(hash string) error {
	_, err := s.db.Exec(`DELETE FROM tokens WHERE hash = ?`, hash)
	return mapErr(err)
}

// DeleteTokensForUser revokes every token issued to a user.
func (s *sqlStore) DeleteTokensForUser(userID string) error {
	_, err := s.db.Exec(`DELETE FROM tokens WHERE user_id = ?`, userID)
	return mapErr(err)
}

// DeleteSessionTokensForUser revokes every session token of a user, leaving
// reset and admin tokens untouched (spec account-auth / 重置后的会话吊销). The
// legacy empty purpose counts as a session.
func (s *sqlStore) DeleteSessionTokensForUser(userID string) error {
	return s.DeleteTokensForUserPurpose(userID, PurposeSession)
}

func (s *sqlStore) DeleteTokensForUserPurpose(userID, purpose string) error {
	var err error
	if purpose == PurposeSession {
		_, err = s.db.Exec(`DELETE FROM tokens WHERE user_id = ? AND purpose IN ('', ?)`, userID, purpose)
	} else {
		_, err = s.db.Exec(`DELETE FROM tokens WHERE user_id = ? AND purpose = ?`, userID, purpose)
	}
	return mapErr(err)
}

// ListTokensForUser returns a user's tokens, newest first.
func (s *sqlStore) ListTokensForUser(userID string) ([]Token, error) {
	rows, err := s.db.Query(`SELECT `+tokenCols+` FROM tokens WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []Token
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, mapErr(rows.Err())
}

// ---------- conversations ----------

const convCols = `id, kind, name, topic, visibility, created_by, created_at, member_ids, temporary_since, expires_at`

func scanConversation(r rowScanner) (Conversation, error) {
	var c Conversation
	var members string
	if err := r.Scan(&c.ID, &c.Kind, &c.Name, &c.Topic, &c.Visibility, &c.CreatedBy, &c.CreatedAt, &members, &c.TemporarySince, &c.ExpiresAt); err != nil {
		return Conversation{}, mapErr(err)
	}
	c.MemberIDs = decodeList(members)
	return c, nil
}

func insertConversation(e interface {
	Exec(string, ...any) (sql.Result, error)
}, c Conversation) error {
	_, err := e.Exec(`INSERT INTO conversations (id, kind, name, name_key, topic, visibility, created_by, created_at, member_ids, temporary_since, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Kind, c.Name, nameKey(c.Name), c.Topic, c.Visibility, c.CreatedBy, c.CreatedAt, encodeList(c.MemberIDs), c.TemporarySince, c.ExpiresAt)
	return mapErr(err)
}

func (s *sqlStore) CreateConversation(c Conversation) error {
	return s.withTx(func(tx *sql.Tx) error { return createConversation(tx, c) })
}

func createConversation(tx *sql.Tx, c Conversation) error {
	if err := insertConversation(tx, c); err != nil {
		return err
	}
	if c.Kind != "channel" || c.CreatedBy == "" {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO members (conversation_id, user_id, joined_at) VALUES (?, ?, ?)`,
		c.ID, c.CreatedBy, c.CreatedAt)
	return err
}

func (s *sqlStore) UpdateChannel(id, name, topic, visibility string) error {
	res, err := s.db.Exec(`UPDATE conversations SET name = ?, name_key = ?, topic = ?, visibility = ?
		WHERE id = ? AND kind = 'channel'`, name, nameKey(name), topic, visibility, id)
	if err != nil {
		return mapErr(err)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return mapErr(err)
}

func (s *sqlStore) ConversationByID(id string) (Conversation, error) {
	return scanConversation(s.db.QueryRow(`SELECT `+convCols+` FROM conversations WHERE id = ? AND (expires_at = 0 OR expires_at > ?)`, id, Now()))
}

func (s *sqlStore) ChannelByNameKey(key string) (Conversation, error) {
	return scanConversation(s.db.QueryRow(`SELECT `+convCols+` FROM conversations WHERE kind = 'channel' AND name_key = ?
		AND (expires_at = 0 OR expires_at > ?)`, nameKey(key), Now()))
}

func (s *sqlStore) ListConversations() ([]Conversation, error) {
	rows, err := s.db.Query(`SELECT ` + convCols + ` FROM conversations ORDER BY id`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	list := []Conversation{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, mapErr(rows.Err())
}

// ListAdminConversations uses indexed lookups for the latest message and only
// counts memberships for the requested page.
const adminConversationLabel = `CASE WHEN c.kind = 'dm' THEN COALESCE((
	SELECT group_concat(name, ' ↔ ') FROM (
		SELECT COALESCE(u.username, peer.value) AS name
		FROM json_each(CASE WHEN json_valid(c.member_ids) THEN c.member_ids ELSE '[]' END) peer
		LEFT JOIN users u ON u.id = peer.value ORDER BY peer.key
	)
), '') ELSE '#' || c.name END`

func (s *sqlStore) CountAdminConversations(ctx context.Context, search string) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM conversations c
		WHERE ? = '' OR instr(lower(`+adminConversationLabel+`), lower(?)) > 0`, search, search).Scan(&count)
	return count, mapErr(err)
}

func (s *sqlStore) ListAdminConversations(ctx context.Context, search string, after AdminConversationCursor, limit int, offset int64) ([]AdminConversationSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH catalog AS (
			SELECT c.id, c.kind, c.topic, c.created_by, c.created_at, c.member_ids,
			       `+adminConversationLabel+` AS label,
			       COALESCE(m.created_at, 0) AS last_at, COALESCE(m.seq, 0) AS message_count
			FROM conversations c LEFT JOIN messages m ON m.pk = (
				SELECT pk FROM messages WHERE conversation_id = c.id ORDER BY seq DESC LIMIT 1
			)
		), page AS MATERIALIZED (
			SELECT * FROM catalog
			WHERE (?1 = '' OR instr(lower(label), lower(?1)) > 0)
			  AND (?2 = '' OR (-last_at, label, id) > (-?3, ?4, ?2))
			ORDER BY last_at DESC, label, id LIMIT ?5 OFFSET ?6
		)
		SELECT p.id, p.kind, p.label, p.topic, COALESCE(u.username, p.created_by), p.created_at,
		       p.last_at, p.message_count,
		       CASE WHEN p.kind = 'dm' THEN json_array_length(CASE WHEN json_valid(p.member_ids) THEN p.member_ids ELSE '[]' END)
		            ELSE (SELECT count(*) FROM members WHERE conversation_id = p.id) END
		FROM page p LEFT JOIN users u ON u.id = p.created_by
		ORDER BY p.last_at DESC, p.label, p.id`, search, after.ID, after.LastAt, after.Label, limit, offset)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []AdminConversationSummary{}
	for rows.Next() {
		var item AdminConversationSummary
		if err := rows.Scan(&item.ID, &item.Kind, &item.Label, &item.Topic, &item.CreatedBy, &item.CreatedAt,
			&item.LastAt, &item.MessageCount, &item.Members); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, item)
	}
	return out, mapErr(rows.Err())
}

// ConversationCatalog returns the visible conversations, membership information
// and most recent message in a single query. Message bodies are sent only to
// members, even for public channels.
func (s *sqlStore) ConversationCatalog(userID string) ([]ConversationSummary, error) {
	rows, err := s.db.Query(`
		WITH catalog AS (
			SELECT c.*, CASE WHEN json_valid(c.member_ids) THEN c.member_ids ELSE '[]' END AS dm_members,
			       me.user_id IS NOT NULL AS channel_member
			FROM conversations c
			LEFT JOIN members me ON me.conversation_id = c.id AND me.user_id = ?1
			WHERE c.expires_at = 0 OR c.expires_at > ?2
		), visible AS (
			SELECT c.*, c.kind = 'dm' OR c.channel_member AS joined
			FROM catalog c WHERE
			  CASE WHEN c.kind = 'dm' THEN EXISTS (SELECT 1 FROM json_each(c.dm_members) WHERE value = ?1)
			       WHEN c.kind = 'channel' AND c.visibility = 'private' THEN c.channel_member OR c.created_by = ?1
			       ELSE 1 END
		)
		SELECT c.id, c.kind, COALESCE(
			CASE WHEN c.kind = 'dm' THEN (
				SELECT u.username FROM json_each(c.dm_members) peer JOIN users u ON u.id = peer.value
				WHERE peer.value <> ?1 AND u.username <> '' ORDER BY peer.key LIMIT 1
			) END, c.name), c.topic, c.visibility, c.created_by, c.created_at, c.member_ids, c.temporary_since, c.expires_at, c.joined,
			CASE WHEN c.kind = 'dm' THEN json_array_length(c.dm_members)
			     ELSE (SELECT count(*) FROM members WHERE conversation_id = c.id) END,
			COALESCE(m.created_at, 0),
			CASE WHEN c.joined AND m.deleted = 0 THEN
				CASE WHEN trim(m.body) = '' THEN COALESCE(
					(SELECT name FROM message_attachments WHERE message_id = m.id), m.body)
					ELSE m.body END
				ELSE '' END
		FROM visible c LEFT JOIN messages m ON m.pk = (
			SELECT pk FROM messages WHERE conversation_id = c.id ORDER BY seq DESC LIMIT 1
		) ORDER BY c.id`, userID, Now())
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var result []ConversationSummary
	for rows.Next() {
		var row ConversationSummary
		conv := &row.Conversation
		var members string
		if err := rows.Scan(&conv.ID, &conv.Kind, &conv.Name, &conv.Topic, &conv.Visibility,
			&conv.CreatedBy, &conv.CreatedAt, &members, &conv.TemporarySince, &conv.ExpiresAt, &row.Joined, &row.MemberCount,
			&row.LastMessageAt, &row.LastMessage); err != nil {
			return nil, mapErr(err)
		}
		conv.MemberIDs = decodeList(members)
		result = append(result, row)
	}
	return result, mapErr(rows.Err())
}

// DeleteConversation removes the conversation, its membership, its messages
// and its seq counter in one transaction.
func (s *sqlStore) DeleteConversation(id string) error {
	return s.withTx(func(tx *sql.Tx) error { return deleteConversation(tx, id) })
}

func deleteConversation(tx *sql.Tx, id string) error {
	res, err := tx.Exec(`DELETE FROM conversations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	for _, q := range []string{
		`DELETE FROM members WHERE conversation_id = ?`,
		`DELETE FROM messages WHERE conversation_id = ?`,
		`DELETE FROM conversation_seq WHERE conversation_id = ?`,
	} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	return nil
}

// DMBetween returns the DM conversation for a pair of users, creating one if it
// does not exist yet. The ID is derived from the sorted pair so both
// participants (and a restart) always land on the same conversation
// (spec chat-rooms / 私聊会话).
func (s *sqlStore) DMBetween(a, b string) (Conversation, error) {
	id := dmID(a, b)
	var out Conversation
	err := s.withTx(func(tx *sql.Tx) error {
		c, err := scanConversation(tx.QueryRow(`SELECT `+convCols+` FROM conversations WHERE id = ?`, id))
		if err == nil {
			out = c
			return nil
		}
		if err != ErrNotFound {
			return err
		}
		out = Conversation{
			ID:        id,
			Kind:      "dm",
			CreatedAt: Now(),
			MemberIDs: []string{minStr(a, b), maxStr(a, b)},
		}
		return insertConversation(tx, out)
	})
	return out, err
}

// dmID builds a stable, collision-free conversation ID from two user IDs.
func dmID(a, b string) string {
	return "dm_" + minStr(a, b) + "_" + maxStr(a, b)
}

func minStr(a, b string) string {
	if a < b {
		return a
	}
	return b
}

func maxStr(a, b string) string {
	if a > b {
		return a
	}
	return b
}

// ---------- members ----------

// AddMember is idempotent: adding an existing member keeps the original row.
func (s *sqlStore) AddMember(m Member) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO members (conversation_id, user_id, joined_at) VALUES (?, ?, ?)`,
		m.ConversationID, m.UserID, m.JoinedAt)
	return mapErr(err)
}

func (s *sqlStore) RemoveMember(conversationID, userID string) error {
	_, err := s.db.Exec(`DELETE FROM members WHERE conversation_id = ? AND user_id = ?`, conversationID, userID)
	return mapErr(err)
}

// IsMember reports channel membership. A DM is membership-by-definition: its
// members are fixed at creation and never listed in the members table.
func (s *sqlStore) IsMember(conversationID, userID string) bool {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM members WHERE conversation_id = ? AND user_id = ?`, conversationID, userID).Scan(&one)
	if err == nil {
		return true
	}
	c, err := s.ConversationByID(conversationID)
	if err != nil || c.Kind != "dm" {
		return false
	}
	for _, id := range c.MemberIDs {
		if id == userID {
			return true
		}
	}
	return false
}

func (s *sqlStore) ListMembers(conversationID string) ([]Member, error) {
	return collectMembers(s.db.Query(`SELECT conversation_id, user_id, joined_at FROM members WHERE conversation_id = ? ORDER BY user_id`, conversationID))
}

func (s *sqlStore) ListChannelMembers() ([]Member, error) {
	return collectMembers(s.db.Query(`SELECT m.conversation_id, m.user_id, m.joined_at FROM members m
		JOIN conversations c ON c.id = m.conversation_id WHERE c.kind = 'channel' ORDER BY m.conversation_id, m.user_id`))
}

func collectMembers(rows *sql.Rows, err error) ([]Member, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var list []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ConversationID, &m.UserID, &m.JoinedAt); err != nil {
			return nil, mapErr(err)
		}
		list = append(list, m)
	}
	return list, mapErr(rows.Err())
}

func (s *sqlStore) JoinedChannelIDs(userID string) ([]string, error) {
	return collectStringColumn(s.db.Query(`SELECT m.conversation_id FROM members m
		JOIN conversations c ON c.id = m.conversation_id WHERE m.user_id = ? AND c.kind = 'channel'
		AND (c.expires_at = 0 OR c.expires_at > ?)`, userID, Now()))
}

func (s *sqlStore) ConversationPeers(userID string) ([]string, error) {
	return collectStringColumn(s.db.Query(`SELECT ?1
		UNION SELECT peer.user_id FROM members own JOIN members peer USING (conversation_id) WHERE own.user_id = ?1
		UNION SELECT peer.value FROM conversations c,
			json_each(CASE WHEN json_valid(c.member_ids) THEN c.member_ids ELSE '[]' END) peer
		WHERE c.kind = 'dm' AND EXISTS (SELECT 1 FROM json_each(
			CASE WHEN json_valid(c.member_ids) THEN c.member_ids ELSE '[]' END) WHERE value = ?1)`, userID))
}

func collectStringColumn(rows *sql.Rows, err error) ([]string, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, mapErr(err)
		}
		values = append(values, value)
	}
	return values, mapErr(rows.Err())
}

func (s *sqlStore) MemberCount(conversationID string) int {
	if c, err := s.ConversationByID(conversationID); err == nil && c.Kind == "dm" {
		return len(c.MemberIDs)
	}
	var n int
	_ = s.db.QueryRow(`SELECT count(*) FROM members WHERE conversation_id = ?`, conversationID).Scan(&n)
	return n
}
