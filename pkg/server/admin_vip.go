package server

import (
	"errors"
	"net/http"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

type vipDurationReq struct {
	Amount int64  `json:"amount"`
	Unit   string `json:"unit"`
}

func vipAudit(a adminSession) storage.AuditEntry {
	return storage.AuditEntry{ActorID: a.user.ID, ActorName: a.user.Username}
}

func (s *Server) apiChangeVIP(w http.ResponseWriter, r *http.Request, a adminSession) {
	var req struct {
		vipDurationReq
		Revoke    bool   `json:"revoke"`
		RequestID string `json:"request_id"`
	}
	if err := decodeBody(w, r, &req); err != nil || len(req.RequestID) > 80 {
		writeErr(w, http.StatusBadRequest, protocol.CodeInvalidArgument)
		return
	}
	var seconds int64
	if !req.Revoke {
		var err error
		seconds, err = storage.VIPDuration(req.Amount, req.Unit)
		if err != nil {
			s.writeVIPErr(w, err)
			return
		}
	}
	uid := r.PathValue("id")
	if req.RequestID == "" {
		req.RequestID = newID("vip_")
	}
	grant, err := s.st.ChangeVIP(uid, a.user.ID+"/"+uid+"/"+req.RequestID, seconds, req.Revoke, vipAudit(a))
	if err != nil {
		s.writeVIPErr(w, err)
		return
	}
	s.publishVIP(uid)
	writeJSON(w, http.StatusOK, grant)
}

func (s *Server) apiBenefitCodes(w http.ResponseWriter, r *http.Request, _ adminSession) {
	w.Header().Set("Cache-Control", "no-store")
	limit := pageLimit(r, 25, 100)
	codes, err := s.st.BenefitCodes(queryInt(r.URL.Query().Get("before")), limit+1)
	if err != nil {
		s.writeStorageErr(w, err)
		return
	}
	var next int64
	if len(codes) > limit {
		codes = codes[:limit]
		next = codes[len(codes)-1].Sequence
	}
	writeJSON(w, http.StatusOK, map[string]any{"codes": codes, "next": next, "server_time": storage.Now()})
}

func (s *Server) apiCreateBenefitCodes(w http.ResponseWriter, r *http.Request, a adminSession) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		vipDurationReq
		Count     int   `json:"count"`
		ExpiresAt int64 `json:"expires_at"`
	}
	if err := decodeBody(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, protocol.CodeInvalidArgument)
		return
	}
	seconds, err := storage.VIPDuration(req.Amount, req.Unit)
	if err != nil {
		s.writeVIPErr(w, err)
		return
	}
	codes, err := s.st.CreateBenefitCodes(seconds, req.ExpiresAt, req.Count, vipAudit(a))
	if err != nil {
		s.writeVIPErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"codes": codes})
}

func (s *Server) apiRevokeBenefitCode(w http.ResponseWriter, r *http.Request, a adminSession) {
	id := r.PathValue("id")
	if err := s.st.RevokeBenefitCode(id, vipAudit(a)); err != nil {
		s.writeVIPErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiClearBenefitDetails(w http.ResponseWriter, r *http.Request, a adminSession) {
	var req struct {
		IDs     []string `json:"ids"`
		From    int64    `json:"from"`
		To      int64    `json:"to"`
		Confirm bool     `json:"confirm"`
		Preview bool     `json:"preview"`
	}
	if err := decodeBody(w, r, &req); err != nil || req.Confirm == req.Preview {
		writeErr(w, http.StatusBadRequest, protocol.CodeInvalidArgument)
		return
	}
	if req.Preview {
		count, err := s.st.CountBenefitDetails(req.IDs, req.From, req.To)
		if err != nil {
			s.writeVIPErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int64{"count": count})
		return
	}
	count, err := s.st.ClearBenefitDetails(req.IDs, req.From, req.To, vipAudit(a))
	if err != nil {
		s.writeVIPErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"count": count})
}

func (s *Server) writeVIPErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrVIPDuration), errors.Is(err, storage.ErrBenefitInvalid):
		writeErr(w, http.StatusBadRequest, protocol.CodeInvalidArgument)
	case errors.Is(err, storage.ErrNotFound):
		writeErr(w, http.StatusNotFound, protocol.CodeNotFound)
	case errors.Is(err, storage.ErrConflict):
		writeErr(w, http.StatusConflict, protocol.CodeInvalidArgument)
	default:
		s.writeStorageErr(w, err)
	}
}
