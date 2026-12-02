package server

import (
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestAdminStartupConfigRequiresSuperAndValidates(t *testing.T) {
	hs, srv, root, _ := adminFixture(t)
	path := filepath.Join(t.TempDir(), "server.json")
	if err := writeDefaultConfig(path, DefaultConfig()); err != nil {
		t.Fatal(err)
	}
	var restarts atomic.Int32
	srv.SetAdminStartup(path, "", "", func() { restarts.Add(1) })

	managerID := makeUser(t, hs, "manager")
	if err := srv.st.SetUserPerms(managerID, []string{PermAccountsManage}); err != nil {
		t.Fatal(err)
	}
	manager := newAdminClient(t, hs)
	if status, body := manager.login("manager"); status != http.StatusOK {
		t.Fatalf("manager login: %d %v", status, body)
	}
	const settings, restart = "/admin/api/server-settings", "/admin/api/server-restart"
	if status, body := manager.get(settings); status != http.StatusOK || body["editor"] != nil {
		t.Fatalf("manager settings: %d %v", status, body)
	}
	if status, _ := manager.post(settings, DefaultConfig()); status != http.StatusForbidden {
		t.Fatalf("manager save status %d", status)
	}
	if status, _ := manager.post(restart, map[string]bool{"confirm": true}); status != http.StatusForbidden {
		t.Fatalf("manager restart status %d", status)
	}
	cfg := DefaultConfig()
	cfg.Listen = "invalid"
	if status, _ := root.post(settings, cfg); status != http.StatusBadRequest {
		t.Fatalf("invalid config status %d", status)
	}
	if saved, err := LoadConfig(path, false); err != nil || saved.Listen != DefaultConfig().Listen {
		t.Fatalf("invalid config altered saved file: %+v, %v", saved, err)
	}
	cfg = DefaultConfig()
	enabled := false
	cfg.AdminConsole = &enabled
	if status, body := root.post(settings, cfg); status != http.StatusOK || body["admin_enabled"] != false {
		t.Fatalf("save staged config: %d %v", status, body)
	}
	if status, _ := root.post(restart, map[string]bool{"confirm": false}); status != http.StatusBadRequest {
		t.Fatalf("unconfirmed restart status %d", status)
	}
	if status, body := root.post(restart, map[string]bool{"confirm": true}); status != http.StatusAccepted || body["admin_enabled"] != false {
		t.Fatalf("confirmed restart: %d %v", status, body)
	}
	if status, _ := root.post(restart, map[string]bool{"confirm": true}); status != http.StatusServiceUnavailable || restarts.Load() != 1 {
		t.Fatalf("duplicate restart status %d, initiated %d times", status, restarts.Load())
	}
}
