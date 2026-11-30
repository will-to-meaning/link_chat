package server

import (
	"errors"
	"time"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

func (s *Server) DashboardVIPExpiries() (map[string]int64, error) {
	return s.st.ActiveVIPExpiries()
}

func (s *Server) opVIPGet(c *Conn, id string) {
	uid, ok := s.requireAuth(c, id)
	if !ok {
		return
	}
	status, err := s.st.VIP(uid)
	if err != nil {
		s.failStorage(c, id, err)
		return
	}
	s.reply(c, id, status)
}

func (s *Server) opVIPRedeem(c *Conn, id string, p protocol.ReqPayload) {
	uid, ok := s.requireAuth(c, id)
	if !ok {
		return
	}
	accountOK, accountWait := s.redeemAccount.Allow(uid)
	if !accountOK {
		s.failVIPRate(c, id, accountWait)
		return
	}
	source := c.remoteAddr
	if ip := peerAddress(source); ip.IsValid() {
		source = ip.String()
	}
	sourceOK, sourceWait := s.redeemSource.Allow(source)
	if !sourceOK {
		s.failVIPRate(c, id, sourceWait)
		return
	}
	var req protocol.VIPRedeemReq
	if err := protocol.DecodePayload(p.Data, &req); err != nil {
		s.fail(c, id, protocol.NewErrorCode(protocol.CodeBenefitCodeInvalid))
		return
	}
	result, err := s.st.RedeemBenefitCode(uid, req.Code)
	var code string
	switch {
	case errors.Is(err, storage.ErrBenefitInvalid):
		code = protocol.CodeBenefitCodeInvalid
	case errors.Is(err, storage.ErrBenefitExpired):
		code = protocol.CodeBenefitCodeExpired
	case errors.Is(err, storage.ErrBenefitRevoked):
		code = protocol.CodeBenefitCodeRevoked
	case errors.Is(err, storage.ErrBenefitUsed):
		code = protocol.CodeBenefitCodeUsed
	case err != nil:
		s.failStorage(c, id, err)
		return
	}
	if code != "" {
		s.fail(c, id, protocol.NewErrorCode(code))
		return
	}
	s.reply(c, id, result)
	s.publishVIP(uid)
}

func (s *Server) failVIPRate(c *Conn, id string, wait time.Duration) {
	err := protocol.NewErrorCode(protocol.CodeRateLimited)
	err.RetryAfterMS = retryAfterMS(wait)
	s.fail(c, id, err)
}

func (s *Server) publishVIP(uid string) {
	s.vipUpdates.Lock()
	defer s.vipUpdates.Unlock()
	status, err := s.st.VIP(uid)
	if err != nil {
		s.log.Error("read VIP for update", "err", err)
		return
	}
	event, err := protocol.NewEvent(protocol.EvVIPUpdated, status)
	if err != nil {
		s.log.Error("encode VIP update", "err", err)
		return
	}
	for _, c := range s.hub.connectionsForUser(uid, nil) {
		c.enqueue(event)
	}
}
