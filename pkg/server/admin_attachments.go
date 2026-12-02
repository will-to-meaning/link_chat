package server

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

type attachmentPolicy struct {
	RetentionHours    int `json:"retention_hours"`
	MaxRetentionHours int `json:"max_retention_hours,omitempty"`
}

func (s *Server) apiServerSettings(w http.ResponseWriter, _ *http.Request, a adminSession) {
	hours, err := s.st.AttachmentRetentionHours()
	if err != nil {
		s.writeStorageErr(w, err)
		return
	}
	startup := s.cfg
	startup.TLSCert, startup.TLSKey = "", ""
	startup.AdminConsole = &startup.AdminEnabled
	var editor *startupEditor
	if a.user.Super && s.adminStartup != nil {
		editor = s.adminStartup.editor()
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, struct {
		Startup                  Config           `json:"startup"`
		Attachment               attachmentPolicy `json:"attachment"`
		TLSCertificateConfigured bool             `json:"tls_certificate_configured"`
		TLSKeyConfigured         bool             `json:"tls_key_configured"`
		SimulationEnabled        bool             `json:"simulation_enabled"`
		StartedAt                int64            `json:"started_at"`
		Editor                   *startupEditor   `json:"editor,omitempty"`
	}{
		Startup:                  startup,
		Attachment:               attachmentPolicy{RetentionHours: hours, MaxRetentionHours: storage.MaxAttachmentRetentionHours},
		TLSCertificateConfigured: s.cfg.TLSCert != "",
		TLSKeyConfigured:         s.cfg.TLSKey != "",
		SimulationEnabled:        s.simulation.enabled.Load(),
		StartedAt:                s.startedAt.UnixMilli(),
		Editor:                   editor,
	})
}

func (s *Server) apiDownloadDMAttachment(w http.ResponseWriter, r *http.Request, a adminSession) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeErr(w, http.StatusMethodNotAllowed, protocol.CodeInvalidArgument)
		return
	}
	cv, err := s.st.ConversationByID(r.PathValue("id"))
	if errors.Is(err, storage.ErrNotFound) || (err == nil && cv.Kind != protocol.KindDM) {
		writeErr(w, http.StatusNotFound, protocol.CodeConversationNotFound)
		return
	}
	if err != nil {
		s.writeStorageErr(w, err)
		return
	}
	msg, err := s.st.MessageByID(r.PathValue("message"))
	if errors.Is(err, storage.ErrNotFound) || (err == nil && (msg.ConversationID != cv.ID || msg.Deleted || msg.Attachment == nil)) {
		writeErr(w, http.StatusNotFound, protocol.CodeMessageNotFound)
		return
	}
	if err != nil {
		s.writeStorageErr(w, err)
		return
	}
	preview := r.URL.Query().Get("preview") == "1"
	previewType := ""
	action := "download_dm_attachment"
	if preview {
		action = "preview_dm_attachment"
		part := msg.Attachment
		meta := protocol.Attachment{Type: part.Type}
		switch {
		case meta.ImageExtension() != "":
			previewType = part.Type
		case strings.HasPrefix(part.Type, "text/plain") && part.Size <= 256<<10:
			previewType = "text/plain; charset=utf-8"
		default:
			writeErrMsg(w, http.StatusUnsupportedMediaType, protocol.CodeInvalidArgument, "此类型的附件支持下载")
			return
		}
	}
	s.serveAttachment(w, msg, previewType, func(data []byte) bool {
		if preview && (http.DetectContentType(data) != previewType ||
			(previewType == "text/plain; charset=utf-8" && !utf8.Valid(data))) {
			writeErrMsg(w, http.StatusUnsupportedMediaType, protocol.CodeInvalidArgument, "附件内容无法预览")
			return false
		}
		err := s.st.AppendAudit(storage.AuditEntry{
			ActorID: a.user.ID, ActorName: a.user.Username, Action: action, Target: cv.ID,
			Detail: map[string]string{"message_id": msg.ID, "filename": msg.Attachment.Name},
		})
		if err != nil {
			s.writeStorageErr(w, err)
			return false
		}
		return true
	})
}

func (s *Server) apiAttachmentPolicy(w http.ResponseWriter, _ *http.Request, _ adminSession) {
	hours, err := s.st.AttachmentRetentionHours()
	if err != nil {
		s.writeStorageErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, attachmentPolicy{RetentionHours: hours, MaxRetentionHours: storage.MaxAttachmentRetentionHours})
}

func (s *Server) apiSetAttachmentPolicy(w http.ResponseWriter, r *http.Request, a adminSession) {
	var req attachmentPolicy
	if err := decodeBody(w, r, &req); err != nil || req.RetentionHours < 1 ||
		req.RetentionHours > storage.MaxAttachmentRetentionHours {
		writeErr(w, http.StatusBadRequest, protocol.CodeInvalidArgument)
		return
	}
	audit := storage.AuditEntry{ActorID: a.user.ID, ActorName: a.user.Username}
	if err := s.st.SetAttachmentRetentionHours(req.RetentionHours, audit); err != nil {
		s.writeStorageErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, attachmentPolicy{RetentionHours: req.RetentionHours, MaxRetentionHours: storage.MaxAttachmentRetentionHours})
}
