package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"testing"
	"time"

	"link-chat/pkg/server"
	"link-chat/pkg/storage"
)

func TestWebRestartReloadsAndRecoversFromBindFailure(t *testing.T) {
	for _, key := range []string{"LINKCHAT_LISTEN", "LINKCHAT_DATA_DIR", "LINKCHAT_ADMIN_ENABLED",
		"LINKCHAT_TLS_CERT", "LINKCHAT_TLS_KEY"} {
		t.Setenv(key, "")
	}
	original, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := original.Addr().String()
	_ = original.Close()
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "server.json")
	cfg := server.DefaultConfig()
	cfg.Listen, cfg.DataDir, cfg.ShutdownGraceSeconds = address, dir, 1
	initial, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, initial, 0600); err != nil {
		t.Fatal(err)
	}
	st, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const password = "restart integration test"
	_, err = server.CreateAdmin(st, "root", func(string) (string, error) { return password, nil })
	closeErr := st.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("prepare administrator: %v, %v", err, closeErr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- serveReloading(ctx, func() (server.Config, error) { return server.LoadConfig(path, false) }, path, "", true)
	}()
	defer func() {
		cancel()
		select {
		case err := <-result:
			if err != nil {
				t.Errorf("server loop: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("server loop did not stop")
		}
	}()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: time.Second}
	base := "http://" + address
	request := func(method, endpoint string, value any) (int, map[string]any) {
		t.Helper()
		body, _ := json.Marshal(value)
		req, err := http.NewRequest(method, base+endpoint, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "link-chat-admin")
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil
		}
		defer resp.Body.Close()
		var data map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&data)
		return resp.StatusCode, data
	}
	wait := func(check func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if check() {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("server did not reach the expected state")
	}
	wait(func() bool {
		status, _ := request(http.MethodGet, "/healthz", nil)
		return status == http.StatusOK
	})
	if status, body := request(http.MethodPost, "/admin/api/login", map[string]string{"username": "root", "password": password}); status != http.StatusOK {
		t.Fatalf("administrator login: %d %v", status, body)
	}
	const settings, restart = "/admin/api/server-settings", "/admin/api/server-restart"
	reload := func(config server.Config) {
		t.Helper()
		if status, body := request(http.MethodPost, settings, config); status != http.StatusOK {
			t.Fatalf("save settings: %d %v", status, body)
		}
		if status, body := request(http.MethodPost, restart, map[string]bool{"confirm": true}); status != http.StatusAccepted {
			t.Fatalf("restart: %d %v", status, body)
		}
	}
	cfg.HeartbeatSeconds = 17
	reload(cfg)
	wait(func() bool {
		status, body := request(http.MethodGet, settings, nil)
		startup, _ := body["startup"].(map[string]any)
		return status == http.StatusOK && startup["heartbeat_seconds"] == float64(17)
	})
	cfg.Listen = occupied.Addr().String()
	reload(cfg)
	wait(func() bool {
		status, body := request(http.MethodGet, settings, nil)
		startup, _ := body["startup"].(map[string]any)
		editor, _ := body["editor"].(map[string]any)
		failure, _ := editor["startup_error"].(string)
		return status == http.StatusOK && startup["listen"] == address && failure != ""
	})
}
