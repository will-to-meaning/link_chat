package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"link-chat/pkg/storage"
)

type shutdownTestStore struct {
	storage.Storage
	requestStarted, releaseRequest       chan struct{}
	checkpointStarted, releaseCheckpoint chan struct{}
}

func (s *shutdownTestStore) Ping(ctx context.Context) error {
	close(s.requestStarted)
	<-s.releaseRequest
	return s.Storage.Ping(ctx)
}

func (s *shutdownTestStore) Checkpoint(ctx context.Context) error {
	close(s.checkpointStarted)
	<-s.releaseCheckpoint
	return s.Storage.Checkpoint(ctx)
}

func TestShutdownDrainsHTTPBeforeCheckpointingSQLite(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DataDir = t.TempDir()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.CreateConversation(storage.Conversation{ID: "room", Kind: "channel", Name: "general"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AppendMessage(storage.Message{ID: "m1", ConversationID: "room", Body: "already committed"}); err != nil {
		t.Fatal(err)
	}
	st := &shutdownTestStore{
		Storage: db, requestStarted: make(chan struct{}), releaseRequest: make(chan struct{}),
		checkpointStarted: make(chan struct{}), releaseCheckpoint: make(chan struct{}),
	}
	releaseRequest := sync.OnceFunc(func() { close(st.releaseRequest) })
	releaseCheckpoint := sync.OnceFunc(func() { close(st.releaseCheckpoint) })
	defer releaseRequest()
	defer releaseCheckpoint()
	srv := New(cfg, st, nil)
	handler := srv.Handler()
	wait := func(done <-chan struct{}) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("shutdown step did not start")
		}
	}
	go handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	wait(st.requestStarted)
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Shutdown() }()
	wait(srv.shuttingDown)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("request admitted after shutdown: %d", rec.Code)
	}
	if err := srv.CloseStorage(); !errors.Is(err, ErrShutdownIncomplete) {
		t.Fatalf("storage accepted close with an active HTTP request: %v", err)
	}
	releaseRequest()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not drain")
	}

	closed := make(chan error, 1)
	go func() { closed <- srv.CloseStorage() }()
	wait(st.checkpointStarted)
	if phase := srv.ShutdownStatus().Phase; phase != ShutdownSyncingStorage {
		t.Fatalf("checkpoint phase = %v", phase)
	}
	releaseCheckpoint()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("storage did not close")
	}
	if status := srv.ShutdownStatus(); status.Phase != ShutdownStorageClosed || status.CheckpointFailed {
		t.Fatalf("storage shutdown status: %+v", status)
	}
	reopened, err := storage.Open(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if msg, err := reopened.MessageByID("m1"); err != nil || msg.Body != "already committed" {
		t.Fatalf("committed message after restart: %+v, %v", msg, err)
	}
}
