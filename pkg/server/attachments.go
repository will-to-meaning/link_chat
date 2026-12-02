package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

func (s *Server) watchAttachmentExpirations(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.st.PurgeExpiredAttachments(storage.Now()); err != nil {
			s.log.Error("purge expired attachments", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func attachmentDailyLimit(vip bool) int64 {
	if vip {
		return protocol.VIPAttachmentDailyBytes
	}
	return protocol.StandardAttachmentDailyBytes
}

func (s *Server) opAttachmentQuota(c *Conn, id string) {
	uid, ok := s.requireAuth(c, id)
	if !ok {
		return
	}
	vip, err := s.st.VIP(uid)
	if err != nil {
		s.failStorage(c, id, err)
		return
	}
	now := storage.Now()
	used, err := s.st.AttachmentUsage(uid, storage.AttachmentDay(now))
	if err != nil {
		s.failStorage(c, id, err)
		return
	}
	limit := attachmentDailyLimit(vip.Active)
	s.reply(c, id, protocol.AttachmentQuotaStatus{
		Limit: limit, Remaining: max(0, limit-used), ResetAt: storage.AttachmentQuotaReset(now),
	})
}

func attachmentError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(protocol.ResPayload{Code: code})
}

func (s *Server) attachmentStorageError(w http.ResponseWriter, err error) {
	s.log.Error("attachment storage", "err", err)
	attachmentError(w, http.StatusServiceUnavailable, protocol.CodeStorageUnavailable)
}

func (s *Server) attachmentUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	w.Header().Set("Cache-Control", "no-store")
	select {
	case <-s.shuttingDown:
		attachmentError(w, http.StatusServiceUnavailable, protocol.CodeShuttingDown)
		return "", false
	default:
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) > 128 {
		attachmentError(w, http.StatusUnauthorized, protocol.CodeUnauthorized)
		return "", false
	}
	uid, sessionErr := s.userForToken(token, storage.PurposeSession)
	if sessionErr != nil {
		status := http.StatusUnauthorized
		if sessionErr.Code == protocol.CodeStorageUnavailable {
			status = http.StatusServiceUnavailable
		}
		attachmentError(w, status, sessionErr.Code)
		return "", false
	}
	if s.isBanned(uid) {
		attachmentError(w, http.StatusForbidden, protocol.CodeAccountBanned)
		return "", false
	}
	return uid, true
}

func (s *Server) attachmentConversation(w http.ResponseWriter, id, uid string, writing bool) (storage.Conversation, bool) {
	cv, err := s.st.ConversationByID(id)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		attachmentError(w, http.StatusNotFound, protocol.CodeConversationNotFound)
	case err != nil:
		s.attachmentStorageError(w, err)
	case !s.isMember(cv, uid):
		attachmentError(w, http.StatusForbidden, protocol.CodeForbidden)
	case writing && !s.canWriteDM(cv, uid):
		attachmentError(w, http.StatusForbidden, protocol.CodeNotFriends)
	default:
		if !writing {
			return cv, true
		}
		if _, muted := s.activeSanction(uid, storage.SanctionMute); !muted {
			return cv, true
		}
		attachmentError(w, http.StatusForbidden, protocol.CodeMuted)
	}
	return storage.Conversation{}, false
}

func (s *Server) takeAttachmentSlot(w http.ResponseWriter) bool {
	select {
	case s.attachmentSlots <- struct{}{}:
		return true
	default:
		attachmentError(w, http.StatusTooManyRequests, protocol.CodeRateLimited)
		return false
	}
}

func (s *Server) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.attachmentUser(w, r)
	if !ok {
		return
	}
	if _, ok := s.attachmentConversation(w, r.PathValue("id"), uid, true); !ok {
		return
	}
	name, nameErr := base64.RawURLEncoding.DecodeString(r.Header.Get("Link-Chat-Filename"))
	caption, captionErr := base64.RawURLEncoding.DecodeString(r.Header.Get("Link-Chat-Caption"))
	clientID := r.Header.Get("Link-Chat-Message-ID")
	if nameErr != nil || !protocol.ValidAttachmentName(string(name)) || captionErr != nil ||
		!utf8.Valid(caption) || clientID == "" || len(clientID) > 128 {
		attachmentError(w, http.StatusBadRequest, protocol.CodeInvalidArgument)
		return
	}
	if len(caption) > s.cfg.MaxMessageBytes {
		attachmentError(w, http.StatusBadRequest, protocol.CodeMessageTooLong)
		return
	}
	if r.ContentLength > protocol.MaxAttachmentBytes {
		attachmentError(w, http.StatusRequestEntityTooLarge, protocol.CodeAttachmentTooLarge)
		return
	}
	var limit int64 = protocol.MaxAttachmentBytes
	if r.ContentLength < 0 || r.ContentLength > protocol.StandardAttachmentBytes {
		vip, err := s.st.VIP(uid)
		if err != nil {
			s.attachmentStorageError(w, err)
			return
		}
		if !vip.Active {
			limit = protocol.StandardAttachmentBytes
			if r.ContentLength > limit {
				attachmentError(w, http.StatusForbidden, protocol.CodeVIPRequired)
				return
			}
		}
	}
	if allowed, delay := s.attachmentRate.Allow(uid); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(delay.Round(time.Second)/time.Second)))
		attachmentError(w, http.StatusTooManyRequests, protocol.CodeRateLimited)
		return
	}
	if !s.takeAttachmentSlot(w) {
		return
	}
	defer func() { <-s.attachmentSlots }()
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Minute))
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			if limit == protocol.StandardAttachmentBytes {
				attachmentError(w, http.StatusForbidden, protocol.CodeVIPRequired)
			} else {
				attachmentError(w, http.StatusRequestEntityTooLarge, protocol.CodeAttachmentTooLarge)
			}
		} else {
			attachmentError(w, http.StatusBadRequest, protocol.CodeInvalidArgument)
		}
		return
	}
	if r.Context().Err() != nil {
		return
	}

	// Refresh authorization after the body arrives. A transfer can run
	// concurrently with a channel leave or session revocation.
	s.accountWrites.RLock()
	defer s.accountWrites.RUnlock()
	s.channelMu.Lock()
	defer s.channelMu.Unlock()
	if _, ok := s.attachmentUser(w, r); !ok {
		return
	}
	cv, ok := s.attachmentConversation(w, r.PathValue("id"), uid, true)
	if !ok {
		return
	}
	vip, err := s.st.VIP(uid)
	if err != nil {
		s.attachmentStorageError(w, err)
		return
	}
	if !vip.Active && len(data) > protocol.StandardAttachmentBytes {
		attachmentError(w, http.StatusForbidden, protocol.CodeVIPRequired)
		return
	}
	id := newID("m_")
	part := &storage.Attachment{Name: string(name), Size: int64(len(data)), Type: http.DetectContentType(data)}
	stored, err := s.st.AppendAttachmentMessage(storage.Message{
		ID: id, ConversationID: cv.ID, AuthorID: uid, Body: string(caption), ClientMsgID: clientID, Attachment: part,
	}, data, attachmentDailyLimit(vip.Active))
	if errors.Is(err, storage.ErrAttachmentQuota) {
		attachmentError(w, http.StatusConflict, protocol.CodeAttachmentDailyQuota)
		return
	}
	if err != nil {
		s.attachmentStorageError(w, err)
		return
	}
	s.ensureSubscribed(cv, uid)
	pm := s.toProtocolMessage(stored)
	w.Header().Set("Content-Type", "application/json")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Second))
	_ = json.NewEncoder(w).Encode(protocol.MessageEvent{Message: pm})
	if stored.ID == id {
		s.announceMessage(uid, cv, pm)
	}
}

func (s *Server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.attachmentUser(w, r)
	if !ok {
		return
	}
	msg, err := s.st.MessageByID(r.PathValue("id"))
	if errors.Is(err, storage.ErrNotFound) || (err == nil && msg.Attachment == nil) {
		attachmentError(w, http.StatusNotFound, protocol.CodeMessageNotFound)
		return
	}
	if err != nil {
		s.attachmentStorageError(w, err)
		return
	}
	if _, ok := s.attachmentConversation(w, msg.ConversationID, uid, false); !ok {
		return
	}
	s.serveAttachment(w, msg, "", nil)
}

// serveAttachment shares the expiry, contention and response policy between
// chat members and administrators after their respective authorization checks.
func (s *Server) serveAttachment(w http.ResponseWriter, msg storage.Message, previewType string, beforeWrite func([]byte) bool) {
	w.Header().Set("Cache-Control", "no-store")
	if msg.Attachment.ExpiresAt <= storage.Now() {
		attachmentError(w, http.StatusGone, protocol.CodeAttachmentExpired)
		return
	}
	if !s.takeAttachmentSlot(w) {
		return
	}
	defer func() { <-s.attachmentSlots }()
	data, err := s.st.AttachmentData(msg.ID)
	if errors.Is(err, storage.ErrNotFound) {
		if msg.Attachment.ExpiresAt <= storage.Now() {
			attachmentError(w, http.StatusGone, protocol.CodeAttachmentExpired)
		} else {
			attachmentError(w, http.StatusNotFound, protocol.CodeMessageNotFound)
		}
		return
	}
	if err != nil {
		s.attachmentStorageError(w, err)
		return
	}
	if beforeWrite != nil && !beforeWrite(data) {
		return
	}
	disposition, contentType := "attachment", "application/octet-stream"
	if previewType != "" {
		disposition, contentType = "inline", previewType
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": msg.Attachment.Name}))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	_, _ = w.Write(data)
}
