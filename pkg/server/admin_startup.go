package server

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"os"
	"sync"

	"link-chat/pkg/protocol"
	"link-chat/pkg/storage"
)

type adminStartup struct {
	path         string
	dataOverride string
	startupError string
	restart      func()
	mu           sync.Mutex
	restarting   bool
}

// SetAdminStartup connects web administration to the command's configuration
// and graceful restart loop. It is configured before serving any requests.
func (s *Server) SetAdminStartup(path, dataOverride, startupError string, restart func()) {
	s.adminStartup = &adminStartup{path: path, dataOverride: dataOverride, startupError: startupError, restart: restart}
}

type startupEditor struct {
	Saved        *Config `json:"saved,omitempty"`
	Defaults     Config  `json:"defaults"`
	Error        string  `json:"error,omitempty"`
	StartupError string  `json:"startup_error,omitempty"`
	Restarting   bool    `json:"restarting"`
}

func editableConfig(cfg Config) Config {
	if cfg.AdminConsole == nil {
		enabled := true
		cfg.AdminConsole = &enabled
	}
	return cfg
}

func (control *adminStartup) readConfig() (Config, error) {
	cfg := DefaultConfig()
	raw, err := os.ReadFile(control.path)
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal(raw, &cfg)
	return editableConfig(cfg), err
}

func (control *adminStartup) editor() *startupEditor {
	control.mu.Lock()
	defer control.mu.Unlock()
	editor := &startupEditor{Defaults: editableConfig(DefaultConfig()), StartupError: control.startupError, Restarting: control.restarting}
	if cfg, err := control.readConfig(); err == nil {
		editor.Saved = &cfg
	} else {
		editor.Error = err.Error()
	}
	return editor
}

func (s *Server) startupWriter(w http.ResponseWriter, a adminSession) *adminStartup {
	if !a.user.Super {
		writeErr(w, http.StatusForbidden, protocol.CodeForbidden)
		return nil
	}
	if s.adminStartup == nil || s.adminStartup.restart == nil {
		writeErrMsg(w, http.StatusServiceUnavailable, protocol.CodeStorageUnavailable, "此服务不支持从网页管理启动配置")
		return nil
	}
	return s.adminStartup
}

func (control *adminStartup) effectiveConfig(cfg Config) (Config, error) {
	applyEnv(&cfg)
	if control.dataOverride != "" {
		cfg.DataDir = control.dataOverride
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	if cfg.TLSCert != "" {
		if _, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey); err != nil {
			return cfg, err
		}
	}
	return cfg, nil
}

func (s *Server) apiSaveServerSettings(w http.ResponseWriter, r *http.Request, a adminSession) {
	control := s.startupWriter(w, a)
	if control == nil {
		return
	}
	control.mu.Lock()
	defer control.mu.Unlock()
	if control.restarting {
		writeErr(w, http.StatusServiceUnavailable, protocol.CodeShuttingDown)
		return
	}
	cfg := DefaultConfig()
	if err := decodeBody(w, r, &cfg); err != nil {
		writeErr(w, http.StatusBadRequest, protocol.CodeInvalidArgument)
		return
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		writeErrMsg(w, http.StatusBadRequest, protocol.CodeInvalidArgument, "日志级别必须为 debug、info、warn 或 error")
		return
	}
	if err := cfg.Validate(); err != nil {
		writeErrMsg(w, http.StatusBadRequest, protocol.CodeInvalidArgument, err.Error())
		return
	}
	if _, err := control.effectiveConfig(cfg); err != nil {
		writeErrMsg(w, http.StatusBadRequest, protocol.CodeInvalidArgument, err.Error())
		return
	}
	if err := writeDefaultConfig(control.path, cfg); err != nil {
		s.log.Error("save startup config", "err", err)
		writeErrMsg(w, http.StatusServiceUnavailable, protocol.CodeStorageUnavailable, "无法写入服务器启动配置")
		return
	}
	s.audit(a.actor(), "server_settings_save", "", nil)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, editableConfig(cfg))
}

func (s *Server) apiRestartServer(w http.ResponseWriter, r *http.Request, a adminSession) {
	control := s.startupWriter(w, a)
	if control == nil {
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if err := decodeBody(w, r, &req); err != nil || !req.Confirm {
		writeErr(w, http.StatusBadRequest, protocol.CodeInvalidArgument)
		return
	}
	control.mu.Lock()
	defer control.mu.Unlock()
	if control.restarting {
		writeErr(w, http.StatusServiceUnavailable, protocol.CodeShuttingDown)
		return
	}
	cfg, err := control.readConfig()
	if err == nil {
		cfg, err = control.effectiveConfig(cfg)
	}
	if err != nil {
		writeErrMsg(w, http.StatusBadRequest, protocol.CodeInvalidArgument, err.Error())
		return
	}
	if err := s.st.AppendAudit(storage.AuditEntry{ActorID: a.user.ID, ActorName: a.user.Username, Action: "server_restart"}); err != nil {
		s.writeStorageErr(w, err)
		return
	}
	control.restarting = true
	writeJSON(w, http.StatusAccepted, map[string]any{
		"listen": cfg.Listen, "tls": cfg.TLSCert != "", "admin_enabled": cfg.AdminEnabled,
	})
	_ = http.NewResponseController(w).Flush()
	control.restart()
}
