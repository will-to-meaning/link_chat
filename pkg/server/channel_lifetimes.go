package server

import (
	"context"
	"errors"
	"time"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

func (s *Server) watchChannelLifetimes(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s.reconcileChannelLifetimes()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) reconcileChannelLifetimes() {
	s.channelMu.Lock()
	defer s.channelMu.Unlock()
	changed, expired, err := s.st.ReconcileChannelLifetimes()
	if err != nil {
		s.log.Error("reconcile channel lifetimes", "err", err)
		return
	}
	for _, cv := range changed {
		s.publishChannelUpdate(cv, cv.Visibility == protocol.ChannelPrivate)
	}
	for _, cv := range expired {
		if err := s.removeChannel(cv, ""); err != nil && !errors.Is(err, storage.ErrNotFound) {
			s.log.Error("remove expired channel", "channel", cv.ID, "err", err)
		}
	}
}

func (s *Server) failChannelChange(c *Conn, id string, err error) {
	var code string
	switch {
	case errors.Is(err, storage.ErrConflict):
		code = protocol.CodeChannelExists
	case errors.Is(err, storage.ErrNotFound):
		code = protocol.CodeChannelNotFound
	case errors.Is(err, storage.ErrChannelPermanentQuota):
		code = protocol.CodeChannelPermanentQuota
	case errors.Is(err, storage.ErrChannelDailyQuota):
		code = protocol.CodeChannelDailyQuota
	case errors.Is(err, storage.ErrChannelLifetime):
		code = protocol.CodeChannelLifetime
	case errors.Is(err, storage.ErrChannelRestoreVIP):
		code = protocol.CodeVIPRequired
	default:
		s.failStorage(c, id, err)
		return
	}
	s.fail(c, id, protocol.NewErrorCode(code))
}
