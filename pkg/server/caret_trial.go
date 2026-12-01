package server

import "link-chat/pkg/protocol"

func (s *Server) opCaretTrial(c *Conn, id string, p protocol.ReqPayload) {
	uid, ok := s.requireAuth(c, id)
	if !ok {
		return
	}
	var req protocol.CaretTrialRequest
	if err := protocol.DecodePayload(p.Data, &req); err != nil ||
		(req.Effect != "" && req.Effect != protocol.CaretEffectNone && !protocol.IsVIPCaretEffect(req.Effect) && !protocol.IsVIPSendEffect(req.Effect)) {
		s.fail(c, id, protocol.NewErrorCode(protocol.CodeInvalidArgument))
		return
	}
	status, err := s.st.CaretTrial(uid, req.Effect)
	if err != nil {
		s.failStorage(c, id, err)
		return
	}
	s.reply(c, id, protocol.CaretTrialStatus(status))
}
