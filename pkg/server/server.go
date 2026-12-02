package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
	"link-chat/pkg/version"
)

// Server wires the hub, the store and the HTTP surface together.
type Server struct {
	cfg Config
	st  storage.Storage
	hub *Hub
	log *slog.Logger

	// authLimiters are per-purpose so a burst of logins cannot exhaust the
	// registration budget or vice versa.
	loginLimit    *rateLimiter
	registerLimit *rateLimiter
	// loginBackoff is the per-address-and-account climb of waits after wrong
	// passwords (spec account-auth / 认证滥用防护). It applies to chat sign-in
	// only; recovery and the admin console keep the plain limiter.
	loginBackoff *loginBackoff
	reqLimit     func() *rateLimiter
	// Per-account limits on friend requests, posts, and likes plus comments.
	friendLimit     *rateLimiter
	postLimit       *rateLimiter
	interactLimit   *rateLimiter
	redeemAccount   *rateLimiter
	redeemSource    *rateLimiter
	attachmentRate  *rateLimiter
	attachmentSlots chan struct{}
	vipUpdates      sync.Mutex

	httpSrv *http.Server

	shutdownOnce       sync.Once
	shuttingDown       chan struct{}
	shutdownPhase      atomic.Uint32
	shutdownForced     atomic.Bool
	shutdownJobsLate   atomic.Bool
	checkpointFailed   atomic.Bool
	shutdownErr        error
	stopExpirationJobs func()

	// Track every request, including upgraded sockets, until its handler has
	// returned. Closing a transport does not stop a write already in progress.
	requests  sync.WaitGroup
	connMu    sync.Mutex
	liveConns map[*Conn]struct{}
	// Channel mutations share ordering so join authorization and discovery
	// events agree with visibility and membership changes.
	channelMu     sync.RWMutex
	accountWrites sync.RWMutex
	adminStartup  *adminStartup
	simulation    simulationState
	// Session locks order chat authentication and revocation for each account.
	sessionLocks [64]sync.Mutex

	// Admin console state.
	startedAt time.Time
	msgs      msgStats
	logRing   *LogRing
	live      activityState
}

// New builds a server. The caller owns the storage handle and must close it.
func New(cfg Config, st storage.Storage, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	s := &Server{
		cfg:          cfg,
		st:           st,
		hub:          NewHub(),
		log:          log,
		shuttingDown: make(chan struct{}),
		liveConns:    make(map[*Conn]struct{}),
		startedAt:    time.Now(),
	}
	s.loginLimit = newRateLimiter(cfg.LoginAttemptsPerMinute, time.Minute, time.Second, 5*time.Minute)
	s.registerLimit = newRateLimiter(cfg.RegisterPerMinute, time.Minute, time.Second, 5*time.Minute)
	s.loginBackoff = newLoginBackoff(cfg.DataDir, log, nil)
	s.friendLimit = newRateLimiter(cfg.FriendRequestsPerHour, time.Hour, time.Second, time.Hour)
	s.postLimit = newRateLimiter(cfg.MomentsPerHour, time.Hour, time.Second, time.Hour)
	s.interactLimit = newRateLimiter(cfg.InteractionsPerMinute, time.Minute, time.Second, time.Minute)
	s.redeemAccount = newRateLimiter(8, time.Minute, time.Second, time.Minute)
	s.redeemSource = newRateLimiter(30, time.Minute, time.Second, time.Minute)
	s.attachmentRate = newRateLimiter(30, time.Minute, time.Second, time.Minute)
	s.attachmentSlots = make(chan struct{}, 8)
	s.simulation.enabled.Store(cfg.SimulationEnabled)
	return s
}

// Handler returns the HTTP handler, so tests can drive it without a real listen.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", s.handleWS)
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("POST /attachments/{id}", s.uploadAttachment)
	mux.HandleFunc("GET /attachments/{id}", s.downloadAttachment)
	// With the console off, nothing under /admin/ is routed, so every path
	// there is a plain 404 (spec admin-console / 后台入口).
	if s.cfg.AdminEnabled {
		s.adminRoutes(mux)
		s.adminPages(mux)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.connMu.Lock()
		select {
		case <-s.shuttingDown:
			s.connMu.Unlock()
			if r.URL.Path == "/healthz" || r.URL.Path == "/ws" {
				http.Error(w, "shutting down", http.StatusServiceUnavailable)
			} else {
				writeErr(w, http.StatusServiceUnavailable, protocol.CodeShuttingDown)
			}
			return
		default:
			s.requests.Add(1)
			s.connMu.Unlock()
		}
		defer s.requests.Done()
		mux.ServeHTTP(w, r)
	})
}

// ListenAndServe runs until ctx is cancelled, then shuts down gracefully.
func (s *Server) ListenAndServe(ctx context.Context) error {
	expirations, stopExpirations := context.WithCancel(ctx)
	var expirationJobs sync.WaitGroup
	expirationJobs.Add(3)
	go func() {
		defer expirationJobs.Done()
		s.watchSanctionExpirations(expirations)
	}()
	go func() {
		defer expirationJobs.Done()
		s.watchAttachmentExpirations(expirations)
	}()
	go func() {
		defer expirationJobs.Done()
		s.watchChannelLifetimes(expirations)
	}()
	stopJobs := func() {
		stopExpirations()
		expirationJobs.Wait()
	}
	defer func() {
		stopExpirations()
		if s.ShutdownPhase() != ShutdownGraceExpired {
			expirationJobs.Wait()
		}
	}()

	httpSrv := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	s.connMu.Lock()
	select {
	case <-s.shuttingDown:
		s.connMu.Unlock()
		return s.Shutdown()
	default:
	}
	s.httpSrv = httpSrv
	s.stopExpirationJobs = stopJobs
	s.connMu.Unlock()

	errCh := make(chan error, 1)
	go func() {
		var err error
		if s.cfg.TLSCert != "" {
			err = httpSrv.ListenAndServeTLS(s.cfg.TLSCert, s.cfg.TLSKey)
		} else {
			err = httpSrv.ListenAndServe()
		}
		errCh <- err
	}()

	s.log.Info("listening", "addr", s.cfg.Listen, "tls", s.cfg.TLSCert != "")

	select {
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return s.Shutdown()
		}
		return err
	case <-ctx.Done():
		return s.Shutdown()
	}
}

// ShutdownPhase describes the current step of a graceful shutdown.
type ShutdownPhase uint32

const (
	ShutdownRunning ShutdownPhase = iota
	ShutdownNotifying
	ShutdownStoppingHTTP
	ShutdownDraining
	ShutdownStoppingJobs
	ShutdownDrained
	ShutdownSyncingStorage
	ShutdownClosingStorage
	ShutdownStorageClosed
	ShutdownStorageFailed
	ShutdownGraceExpired
)

var (
	ErrShutdownIncomplete = errors.New("shutdown could not finish after closing transports")
	ErrShutdownForced     = errors.New("shutdown exceeded its grace period")
)

type ShutdownStatus struct {
	Phase            ShutdownPhase
	Forced           bool
	JobsLate         bool
	CheckpointFailed bool
}

func (s *Server) ShutdownPhase() ShutdownPhase {
	return ShutdownPhase(s.shutdownPhase.Load())
}

func (s *Server) ShutdownStatus() ShutdownStatus {
	return ShutdownStatus{
		Phase: s.ShutdownPhase(), Forced: s.shutdownForced.Load(),
		JobsLate: s.shutdownJobsLate.Load(), CheckpointFailed: s.checkpointFailed.Load(),
	}
}

// Shutdown stops accepting connections, tells clients to go away, waits for the
// grace period, then returns (spec server-runtime / 优雅关停).
func (s *Server) Shutdown() error {
	s.shutdownOnce.Do(func() {
		s.shutdownPhase.Store(uint32(ShutdownNotifying))
		s.log.Info("shutting down")
		s.connMu.Lock()
		close(s.shuttingDown)
		httpSrv := s.httpSrv
		stopExpirationJobs := s.stopExpirationJobs
		connections := make([]*Conn, 0, len(s.liveConns))
		for c := range s.liveConns {
			connections = append(connections, c)
		}
		s.connMu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownGrace)
		defer cancel()
		simulationDone := s.stopSimulation()
		simulationDeletionDone := s.stopSimulationDeletion()
		notice, _ := protocol.NewEvent(protocol.EvShutdown, protocol.ShutdownEvent{Reason: "server restarting"})
		for _, c := range connections {
			c.startDrain(notice)
		}

		s.shutdownPhase.Store(uint32(ShutdownStoppingHTTP))
		if httpSrv != nil {
			if err := httpSrv.Shutdown(ctx); err != nil {
				s.shutdownForced.Store(true)
				s.log.Warn("http shutdown incomplete", "err", err)
				_ = httpSrv.Close()
			}
		}

		// Give live connections the grace period to finish their in-flight work,
		// then stop waiting. Waiting is what guarantees an acknowledged message
		// has actually been persisted before the caller closes storage
		// (spec server-runtime / 关停不丢已确认消息).
		done := make(chan struct{})
		s.shutdownPhase.Store(uint32(ShutdownDraining))
		go func() {
			s.requests.Wait()
			close(done)
		}()
		if !waitShutdown(ctx, done) {
			s.shutdownForced.Store(true)
			s.log.Warn("shutdown grace expired; closing remaining transports")
			for _, c := range connections {
				c.close()
			}
			// A request may still be committing after its socket closes.
			forcedWait := time.NewTimer(2 * time.Second)
			defer forcedWait.Stop()
			select {
			case <-done:
			case <-forcedWait.C:
				s.shutdownPhase.Store(uint32(ShutdownGraceExpired))
				s.shutdownErr = ErrShutdownIncomplete
				return
			}
		}
		s.log.Info("all request handlers drained")
		s.shutdownPhase.Store(uint32(ShutdownStoppingJobs))
		jobsDone := make(chan struct{})
		go func() {
			defer close(jobsDone)
			if stopExpirationJobs != nil {
				stopExpirationJobs()
			}
			for _, done := range []<-chan struct{}{simulationDone, simulationDeletionDone} {
				if done != nil {
					<-done
				}
			}
			s.hub.Close()
		}()
		if !s.waitForShutdownJobs(ctx, jobsDone) {
			s.shutdownPhase.Store(uint32(ShutdownGraceExpired))
			s.shutdownErr = ErrShutdownIncomplete
			return
		}
		s.shutdownPhase.Store(uint32(ShutdownDrained))
	})
	return s.shutdownErr
}

func (s *Server) waitForShutdownJobs(ctx context.Context, done <-chan struct{}) bool {
	if waitShutdown(ctx, done) {
		return true
	}
	s.shutdownJobsLate.Store(true)
	s.log.Warn("shutdown grace expired while stopping background jobs")
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

func waitShutdown(ctx context.Context, done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	case <-ctx.Done():
		select {
		case <-done:
			return true
		default:
			return false
		}
	}
}

// CloseStorage checkpoints committed WAL pages and then closes the database.
// The command calls it after ListenAndServe has finished draining all writers.
func (s *Server) CloseStorage() error {
	if s.ShutdownPhase() != ShutdownDrained {
		return ErrShutdownIncomplete
	}
	s.shutdownPhase.Store(uint32(ShutdownSyncingStorage))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err := s.st.Checkpoint(ctx)
	cancel()
	if err != nil {
		s.checkpointFailed.Store(true)
		s.log.Warn("SQLite checkpoint incomplete; continuing to close storage", "err", err)
	}
	s.shutdownPhase.Store(uint32(ShutdownClosingStorage))
	if err := s.st.Close(); err != nil {
		s.shutdownPhase.Store(uint32(ShutdownStorageFailed))
		return errors.Join(ErrShutdownIncomplete, err)
	}
	s.shutdownPhase.Store(uint32(ShutdownStorageClosed))
	if s.shutdownForced.Load() || s.shutdownJobsLate.Load() {
		return ErrShutdownForced
	}
	return nil
}

// handleHealth reports whether the process can serve traffic and whether the
// store answers, which is what a load balancer needs to decide
// (spec server-runtime / 健康检查).
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	select {
	case <-s.shuttingDown:
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("shutting down\n"))
		return
	default:
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err := s.st.Ping(ctx); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("storage unavailable\n"))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

// maxInFlightPerConn bounds concurrent request handlers for one connection, so a
// pipelining client cannot make the server hold unbounded work in memory.
const maxInFlightPerConn = 8

// handleWS upgrades a request into a chat connection.
func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// A terminal client is not a browser; the origin check only serves to
		// stop drive-by browser connections, and a terminal client never sends
		// Origin. Keep the default same-origin rule for that reason.
		InsecureSkipVerify: false,
	})
	if err != nil {
		s.log.Warn("websocket accept failed", "err", err, "addr", r.RemoteAddr)
		return
	}
	ws.SetReadLimit(s.cfg.MaxFrameBytes)

	c := &Conn{
		ws:          ws,
		hub:         s.hub,
		srv:         s,
		out:         make(chan protocol.Frame, s.cfg.SendQueueDepth),
		closed:      make(chan struct{}),
		drained:     make(chan struct{}),
		remoteAddr:  s.clientAddr(r),
		connectedAt: storage.Now(),
		sem:         make(chan struct{}, maxInFlightPerConn),
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	s.connMu.Lock()
	select {
	case <-s.shuttingDown:
		s.connMu.Unlock()
		c.close()
		return
	default:
	}
	s.liveConns[c] = struct{}{}
	s.connMu.Unlock()
	defer func() {
		s.connMu.Lock()
		delete(s.liveConns, c)
		s.connMu.Unlock()
	}()

	// The write loop is waited for on the way out: it holds the socket, and a
	// lingering writer would race a closed connection during shutdown.
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.writeLoop(ctx)
	}()

	first := s.hub.attach(c)
	s.log.Debug("connect", "addr", c.remoteAddr)
	defer func() {
		// Close the socket first so no new request handlers can start, then wait
		// for the ones already running. Without this wait, handleWS returns while
		// a handler is still writing to the store: Shutdown's connection counter
		// would drop to zero early and the caller could close storage underneath
		// a live request.
		c.close()
		c.handlers.Wait()
		c.wg.Wait()

		s.clearChannelView(c, "")
		wentOffline, userID := s.hub.detach(c)
		if wentOffline && userID != "" {
			s.accountWrites.RLock()
			if _, err := s.st.UserByID(userID); err == nil {
				s.broadcastPresence(userID, false)
				s.adminNotifyPresence(userID, false)
			}
			s.accountWrites.RUnlock()
		}
		if userID != "" {
			s.log.Info("offline", "user", s.userName(userID), "addr", c.remoteAddr)
		} else {
			s.log.Debug("connection closed", "addr", c.remoteAddr)
		}
	}()

	if first {
		// Presence is broadcast only once the user is actually authenticated;
		// attach already counted a pre-auth connection, so nothing to do here.
		_ = first
	}

	c.touch()
	c.readLoop(ctx)
}

// peerAddress removes the ephemeral TCP port before applying per-IP limits.
func peerAddress(remote string) netip.Addr {
	if peer, err := netip.ParseAddrPort(remote); err == nil {
		return peer.Addr().WithZone("").Unmap()
	}
	if peer, err := netip.ParseAddr(remote); err == nil {
		return peer.WithZone("").Unmap()
	}
	return netip.Addr{}
}

func (s *Server) trustedProxy(peer netip.Addr) bool {
	if !s.cfg.TrustProxy {
		return false
	}
	for _, prefix := range s.cfg.trustedProxyPrefixes {
		if prefix.Contains(peer) {
			return true
		}
	}
	return false
}

// clientAddr walks from the immediate proxy back to the first untrusted hop.
func (s *Server) clientAddr(r *http.Request) string {
	peer := peerAddress(r.RemoteAddr)
	if !peer.IsValid() {
		return r.RemoteAddr
	}
	if !s.trustedProxy(peer) {
		return peer.String()
	}
	forwarded := r.Header.Values("X-Forwarded-For")
	addr := peer
	for i := len(forwarded) - 1; i >= 0; i-- {
		hops := strings.Split(forwarded[i], ",")
		for j := len(hops) - 1; j >= 0; j-- {
			if !s.trustedProxy(addr) {
				return addr.String()
			}
			var err error
			addr, err = netip.ParseAddr(strings.TrimSpace(hops[j]))
			if err != nil || addr.Zone() != "" {
				return peer.String()
			}
			addr = addr.Unmap()
		}
	}
	return addr.String()
}

// handleFrame dispatches one decoded frame. It owns the request/response
// envelope so individual handlers only deal with their own payload.
func (s *Server) handleFrame(ctx context.Context, c *Conn, f protocol.Frame) {
	switch f.Type {
	case protocol.TypeHello:
		if c.helloDone {
			c.enqueueMust(protocol.NewErrorCodeFrame(f.ID, protocol.CodeProtocolViolation))
			return
		}
		s.handleHello(ctx, c, f)
	case protocol.TypeReq:
		// Nothing may be requested before the handshake completes
		// (spec chat-protocol / 首个帧不是 hello).
		if !c.helloDone {
			c.writeThenClose(mustErrFrame(protocol.NewErrorCodeFrame(f.ID, protocol.CodeProtocolViolation)))
			return
		}
		s.handleRequest(ctx, c, f)
	default:
		c.enqueueMust(protocol.NewErrorCodeFrame(f.ID, protocol.CodeProtocolViolation))
	}
}

// handleHello performs version negotiation. It must be the first frame
// (spec chat-protocol / 协议版本协商).
func (s *Server) handleHello(ctx context.Context, c *Conn, f protocol.Frame) {
	var p protocol.HelloPayload
	if err := protocol.DecodePayload(f.Payload, &p); err != nil {
		c.enqueueMust(protocol.NewErrorCodeFrame(f.ID, protocol.CodeMalformed))
		c.close()
		return
	}
	if p.Version > protocol.Version {
		e := protocol.NewErrorCode(protocol.CodeVersionUnsupported)
		// Include the range so a client can tell the user what to upgrade.
		e.Message = e.Message + "; server supports up to v" + itoa(protocol.Version)
		c.writeThenClose(mustErrFrame(protocol.NewError(f.ID, e)))
		return
	}
	// The release version rides in the existing client field as
	// "<name>/<x.y.z>"; an older client sends just a name and is "unknown"
	// (spec chat-protocol / 握手交换发布版本).
	if _, v, ok := version.ParseTag(p.Client); ok {
		c.clientVersion = v.String()
	}
	if s.cfg.HasMinClient {
		_, v, ok := version.ParseTag(p.Client)
		if !ok || v.Less(s.cfg.MinClient) {
			s.log.Warn("client outdated", "addr", c.remoteAddr, "client", c.clientLabel(), "min", s.cfg.MinClient.String())
			c.writeThenClose(mustErrFrame(protocol.NewErrorData(f.ID,
				protocol.NewErrorCode(protocol.CodeClientOutdated),
				protocol.ClientOutdatedData{MinVersion: s.cfg.MinClient.String(), ClientVersion: c.clientVersion})))
			return
		}
	}
	c.helloDone = true
	ack, err := protocol.NewRes(f.ID, protocol.HelloPayload{
		Version:              protocol.Version,
		Server:               version.ClientTag("link-chat"),
		ChannelUpdate:        true,
		ChannelLifetimes:     true,
		VIPMembership:        true,
		CaretEffects:         true,
		SendEffects:          true,
		Attachments:          true,
		AttachmentVIPLimits:  true,
		AttachmentDailyQuota: true,
	})
	c.enqueueMust(ack, err)
}

// handleRequest routes one request, enforcing per-connection rate limits and the
// duplicate-ID rule.
func (s *Server) handleRequest(ctx context.Context, c *Conn, f protocol.Frame) {
	select {
	case <-s.shuttingDown:
		s.fail(c, f.ID, protocol.NewErrorCode(protocol.CodeShuttingDown))
		return
	default:
	}
	var p protocol.ReqPayload
	if err := protocol.DecodePayload(f.Payload, &p); err != nil {
		c.enqueueMust(protocol.NewErrorCodeFrame(f.ID, protocol.CodeMalformed))
		return
	}
	if p.Op == "" {
		c.enqueueMust(protocol.NewErrorCodeFrame(f.ID, protocol.CodeInvalidArgument))
		return
	}
	if !c.claimRequestID(f.ID) {
		c.enqueueMust(protocol.NewErrorCodeFrame(f.ID, protocol.CodeDuplicateRequestID))
		return
	}

	// Per-connection request budget. Auth has its own, stricter limiter, so it
	// is exempt here to avoid double-counting.
	if !isAuthOp(p.Op) {
		lim := s.limiterFor(c)
		if ok, wait := lim.Allow(c.remoteAddr); !ok {
			c.releaseRequestID(f.ID)
			e := protocol.NewErrorCode(protocol.CodeRateLimited)
			e.RetryAfterMS = retryAfterMS(wait)
			c.enqueueMust(protocol.NewError(f.ID, e))
			return
		}
	}

	// Handling runs off the read loop so one slow request (a password hash, a
	// big history page) cannot delay heartbeats or other requests. The ID stays
	// claimed until the handler finishes, which is what makes an in-flight
	// duplicate detectable.
	if !c.spawn(func() {
		defer c.releaseRequestID(f.ID)
		s.dispatch(ctx, c, f.ID, p)
	}) {
		c.releaseRequestID(f.ID)
		s.fail(c, f.ID, protocol.NewErrorCode(protocol.CodeShuttingDown))
	}
}

// limiterFor returns a limiter scoped to the connection, created lazily. A
// per-connection budget is what the spec describes ("同一连接"), and it keeps
// one abusive client from spending everyone else's allowance.
func (s *Server) limiterFor(c *Conn) *rateLimiter {
	c.limiterOnce.Do(func() {
		c.limiter = newRateLimiter(s.cfg.RequestsPerSecond, time.Second, time.Second, time.Minute)
	})
	return c.limiter
}

func isAuthOp(op string) bool {
	switch op {
	case protocol.OpAuthRegister, protocol.OpAuthLogin, protocol.OpAuthResume, protocol.OpAuthLogout,
		protocol.OpRecoverQuestion, protocol.OpRecoverVerify, protocol.OpRecoverReset:
		// Recovery has its own stricter limiter, so it must not also be counted
		// against the general per-connection budget.
		return true
	}
	return false
}

// dispatch is split out so each handler is testable on its own.
func (s *Server) dispatch(ctx context.Context, c *Conn, id string, p protocol.ReqPayload) {
	s.accountWrites.RLock()
	defer s.accountWrites.RUnlock()
	select {
	case <-c.closed:
		return
	default:
	}
	switch p.Op {
	case protocol.OpAuthRegister:
		s.opRegister(c, id, p)
	case protocol.OpAuthLogin:
		s.opLogin(c, id, p)
	case protocol.OpAuthResume:
		s.opResume(c, id, p)
	case protocol.OpAuthLogout:
		s.opLogout(c, id, p)

	case protocol.OpRecoverQuestion:
		s.opRecoverQuestion(c, id, p)
	case protocol.OpRecoverVerify:
		s.opRecoverVerify(c, id, p)
	case protocol.OpRecoverReset:
		s.opRecoverReset(c, id, p)

	case protocol.OpChannelList:
		s.opChannelList(c, id)
	case protocol.OpChannelCreate, protocol.OpChannelCreatePrivate:
		s.opChannelCreate(c, id, p)
	case protocol.OpChannelUpdate:
		s.opChannelUpdate(c, id, p)
	case protocol.OpChannelJoin:
		s.opChannelJoin(c, id, p)
	case protocol.OpChannelLeave:
		s.opChannelLeave(c, id, p)
	case protocol.OpChannelDelete:
		s.opChannelDelete(c, id, p)
	case protocol.OpDMOpen:
		s.opDMOpen(c, id, p)
	case protocol.OpUserList:
		s.opUserList(c, id)

	case protocol.OpMessageSend:
		s.opMessageSend(c, id, p)
	case protocol.OpMessageEdit:
		s.opMessageEdit(c, id, p)
	case protocol.OpMessageDelete:
		s.opMessageDelete(c, id, p)
	case protocol.OpMessageHistory:
		s.opMessageHistory(c, id, p)
	case protocol.OpAttachmentQuota:
		s.opAttachmentQuota(c, id)

	case protocol.OpPresencePing:
		s.opPing(c, id, p)

	case protocol.OpSettingsGet:
		s.opSettingsGet(c, id)
	case protocol.OpSettingsPut:
		s.opSettingsPut(c, id, p)
	case protocol.OpVIPGet:
		s.opVIPGet(c, id)
	case protocol.OpVIPRedeem:
		s.opVIPRedeem(c, id, p)
	case protocol.OpCaretTrial:
		s.opCaretTrial(c, id, p)

	case protocol.OpFriendRequest:
		s.opFriendRequest(c, id, p)
	case protocol.OpFriendRespond:
		s.opFriendRespond(c, id, p)
	case protocol.OpFriendList:
		s.opFriendList(c, id)
	case protocol.OpFriendRemove:
		s.opFriendRemove(c, id, p)
	case protocol.OpFriendBlock:
		s.opFriendBlock(c, id, p)
	case protocol.OpFriendUnblock:
		s.opFriendUnblock(c, id, p)

	case protocol.OpProfileGet:
		s.opProfileGet(c, id, p)
	case protocol.OpProfileUpdate:
		s.opProfileUpdate(c, id, p)

	case protocol.OpMomentPost:
		s.opMomentPost(c, id, p)
	case protocol.OpMomentTimeline:
		s.opMomentTimeline(c, id, p)
	case protocol.OpMomentDelete:
		s.opMomentDelete(c, id, p)
	case protocol.OpMomentLike:
		s.opMomentLike(c, id, p)
	case protocol.OpMomentComment:
		s.opMomentComment(c, id, p)
	case protocol.OpMomentComments:
		s.opMomentComments(c, id, p)
	case protocol.OpMomentCommentDelete:
		s.opMomentCommentDelete(c, id, p)
	case protocol.OpMomentNotifications:
		s.opMomentNotifications(c, id)
	case protocol.OpMomentNotifRead:
		s.opMomentNotifRead(c, id)
	case protocol.OpMomentUnread:
		s.opMomentUnread(c, id)

	default:
		c.enqueueMust(protocol.NewErrorCodeFrame(id, protocol.CodeInvalidArgument))
	}
}

// reply sends a successful response.
func (s *Server) reply(c *Conn, id string, data any) {
	f, err := protocol.NewRes(id, data)
	if err != nil {
		s.log.Error("encode response", "err", err)
		return
	}
	c.enqueue(f)
}

// fail sends a structured error response.
func (s *Server) fail(c *Conn, id string, e *protocol.Error) {
	f, err := protocol.NewError(id, e)
	if err != nil {
		s.log.Error("encode error", "err", err)
		return
	}
	c.enqueue(f)
}

// event pushes a server event to one connection.
func (s *Server) event(c *Conn, name string, data any) {
	f, err := protocol.NewEvent(name, data)
	if err != nil {
		s.log.Error("encode event", "err", err)
		return
	}
	c.enqueue(f)
}

// broadcastPresence tells everyone who shares a conversation with userID that
// their online state changed.
func (s *Server) broadcastPresence(userID string, online bool) {
	if !s.hub.hasClients() {
		return
	}
	u, err := s.st.UserByID(userID)
	if err != nil {
		return
	}
	// Who cares? Everyone who shares at least one conversation.
	targets := s.sharedConversationPeers(userID)
	f, err := protocol.NewEvent(protocol.EvPresence, protocol.PresenceEvent{
		UserID:   userID,
		Username: u.Username,
		Online:   online,
	})
	if err != nil {
		return
	}
	s.hub.broadcastToUsers(targets, f)
}

// sharedConversationPeers lists users who share any conversation with userID,
// including userID itself so their own other devices stay in sync.
func (s *Server) sharedConversationPeers(userID string) []string {
	peers, err := s.st.ConversationPeers(userID)
	if err != nil {
		return nil
	}
	return peers
}

// isMember checks membership for either conversation kind.
func (s *Server) isMember(cv storage.Conversation, userID string) bool {
	if cv.Kind == protocol.KindDM {
		for _, id := range cv.MemberIDs {
			if id == userID {
				return true
			}
		}
		return false
	}
	return s.st.IsMember(cv.ID, userID)
}

// membersOf returns every participant, whichever way membership is stored.
func (s *Server) membersOf(cv storage.Conversation) []string {
	if cv.Kind == protocol.KindDM {
		return cv.MemberIDs
	}
	list, err := s.st.ListMembers(cv.ID)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, m.UserID)
	}
	return out
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

// mustErrFrame unwraps a frame constructor whose only failure mode is a JSON
// encoding error on a payload this package built, which cannot happen.
func mustErrFrame(f protocol.Frame, err error) protocol.Frame {
	if err != nil {
		return protocol.Frame{Type: protocol.TypeError}
	}
	return f
}
