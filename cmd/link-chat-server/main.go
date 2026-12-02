// Command link-chat-server runs the chat server.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"golang.org/x/term"

	"link-chat/pkg/dirlock"
	"link-chat/pkg/server"
	"link-chat/pkg/server/live"
	"link-chat/pkg/storage"
	"link-chat/pkg/version"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		configPath = flag.String("config", "server.json", "path to the server config file")
		dataDir    = flag.String("data", "", "override the data directory from the config")
		genConfig  = flag.Bool("init", true, "write a default config file when none exists")
		showVer    = flag.Bool("version", false, "print the version and exit")
		plain      = flag.Bool("plain", false, "write ordinary logs instead of the live terminal dashboard")
		mkAdmin    = flag.String("create-admin", "", "create or promote this account to super administrator, then exit (server must be stopped)")
		resetPw    = flag.String("reset-password", "", "set a new password for this account, then exit (server must be stopped)")
	)
	flag.Parse()
	if *showVer {
		fmt.Println("link-chat-server " + version.String())
		return 0
	}

	load := func() (server.Config, error) {
		cfg, err := server.LoadConfig(*configPath, *genConfig)
		if *dataDir != "" {
			cfg.DataDir = *dataDir
		}
		return cfg, err
	}
	if *mkAdmin != "" || *resetPw != "" {
		cfg, err := load()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		lock, err := lockData(cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer lock.Release()
		return runAdminCommand(cfg.DataDir, *mkAdmin, *resetPw)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serveReloading(ctx, load, absOrSame(*configPath), *dataDir, *plain); err != nil {
		fmt.Fprintln(os.Stderr, "link-chat-server:", err)
		return 1
	}
	return 0
}

func serveReloading(ctx context.Context, load func() (server.Config, error), configPath, dataOverride string, plain bool) error {
	var lastConfig, fallback *server.Config
	var startupError string
	for ctx.Err() == nil {
		var cfg server.Config
		var err error
		if fallback != nil {
			cfg, fallback = *fallback, nil
		} else {
			cfg, err = load()
		}
		var restart bool
		if err == nil {
			restart, err = runService(ctx, cfg, configPath, dataOverride, startupError, plain)
		}
		if restart && ctx.Err() == nil && errors.Is(err, server.ErrShutdownForced) {
			// A timed-out transport was forced closed, but storage has safely
			// drained and closed. The requested restart can still proceed.
			fmt.Fprintln(os.Stderr, "link-chat-server:", err)
			err = nil
		}
		if err != nil {
			if lastConfig != nil && ctx.Err() == nil && !errors.Is(err, server.ErrShutdownIncomplete) &&
				!errors.Is(err, server.ErrShutdownForced) {
				startupError = err.Error()
				fmt.Fprintln(os.Stderr, "link-chat-server: restart failed, restoring previous running configuration:", err)
				fallback, lastConfig = lastConfig, nil
				continue
			}
			return err
		}
		if !restart {
			break
		}
		lastConfig, startupError = &cfg, ""
	}
	return nil
}

func lockData(cfg server.Config) (*dirlock.Lock, error) {
	if err := cfg.EnsureDataDir(); err != nil {
		return nil, err
	}
	// One process at a time owns the data directory: the server, or one of the
	// commands below.
	lock, err := dirlock.Acquire(cfg.DataDir)
	if errors.Is(err, dirlock.ErrLocked) {
		return nil, fmt.Errorf("%s is in use by another link-chat-server; stop it first", absOrSame(cfg.DataDir))
	}
	return lock, err
}

func runService(parent context.Context, cfg server.Config, configPath, dataOverride, startupError string, plain bool) (bool, error) {
	lock, err := lockData(cfg)
	if err != nil {
		return false, err
	}
	releaseLock := true
	defer func() {
		if releaseLock {
			_ = lock.Release()
		}
	}()

	// The admin overview shows the last lines of the same log, formatted the
	// same way but without colour.
	ring := server.NewLogRing()
	level := parseLevel(cfg.LogLevel)
	// The terminal is written through a queue: a console that stops reading
	// (a Windows QuickEdit selection pauses stderr) must not stall requests
	// that log, which once left sign-ins hanging with no reply.
	stderr := server.NewAsyncWriter(os.Stderr)
	defer stderr.Close(2 * time.Second)
	plainLogger := slog.New(server.NewTeeHandler(
		server.NewLogHandler(stderr, level, server.ColorWanted(os.Stderr)),
		server.NewLogHandler(ring, level, false),
	))
	slog.SetDefault(plainLogger)

	st, err := storage.Open(cfg.DataDir)
	if err != nil {
		plainLogger.Error("open storage", "err", err)
		return false, err
	}
	ctx, stop := context.WithCancel(parent)
	defer stop()

	var screen tcell.Screen
	var logs *live.LogSink
	logger := plainLogger
	if useLiveTerminal(plain, term.IsTerminal(int(os.Stdout.Fd()))) {
		screen, err = live.Open()
		if err != nil {
			plainLogger.Warn("cannot open live terminal", "err", err)
		} else {
			logs = live.NewLogSink()
			logger = slog.New(server.NewTeeHandler(
				server.NewLogHandler(logs, level, false),
				server.NewLogHandler(ring, level, false),
			))
			slog.SetDefault(logger)
		}
	}
	srv := server.New(cfg, st, logger)
	var restart atomic.Bool
	srv.SetAdminStartup(configPath, dataOverride, startupError, func() {
		restart.Store(true)
		stop()
	})
	srv.SetLogRing(ring)
	logger.Info("starting link_chat server",
		"version", version.String(),
		"min_client_version", minClientLabel(cfg),
		"admin", adminLabel(cfg),
		"data_dir", absOrSame(cfg.DataDir),
		"heartbeat", cfg.HeartbeatSeconds,
		"max_message_bytes", cfg.MaxMessageBytes,
	)

	serve := func() error {
		serveErr := srv.ListenAndServe(ctx)
		if errors.Is(serveErr, server.ErrShutdownIncomplete) {
			return serveErr
		}
		if err := srv.Shutdown(); err != nil {
			// The process exits without touching storage while writers remain.
			return errors.Join(serveErr, err)
		}
		if serveErr != nil {
			return errors.Join(serveErr, st.Close())
		}
		return srv.CloseStorage()
	}
	if screen == nil {
		err = serve()
	} else {
		finished := make(chan error, 1)
		go func() {
			finished <- serve()
		}()
		err = live.Run(ctx, screen, srv, logs, openBrowser, stop, finished)
		slog.SetDefault(plainLogger)
	}
	if err != nil {
		releaseLock = !errors.Is(err, server.ErrShutdownIncomplete)
		return restart.Load(), err
	}
	plainLogger.Info("bye")
	return restart.Load(), nil
}

func useLiveTerminal(plain, stdout bool) bool { return !plain && stdout }

func openBrowser(address string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address).Run()
	case "darwin":
		return exec.Command("open", address).Run()
	default:
		return exec.Command("xdg-open", address).Run()
	}
}

// runAdminCommand performs -create-admin or -reset-password and returns the
// exit status.
func runAdminCommand(dataDir, mkAdmin, resetPw string) int {
	st, err := storage.Open(dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "link-chat-server:", err)
		return 1
	}
	defer st.Close()
	if mkAdmin != "" {
		res, err := server.CreateAdmin(st, mkAdmin, readPassword)
		if err != nil {
			fmt.Fprintln(os.Stderr, "link-chat-server:", err)
			return 1
		}
		if res.Created {
			fmt.Printf("created super administrator %s\n", res.Username)
		} else {
			fmt.Printf("%s is now the super administrator (password unchanged)\n", res.Username)
		}
		return 0
	}
	if err := server.ResetPasswordCLI(st, resetPw, readPassword); err != nil {
		fmt.Fprintln(os.Stderr, "link-chat-server:", err)
		return 1
	}
	fmt.Printf("password for %s changed; all of its sessions were signed out\n", resetPw)
	return 0
}

// stdin is shared so successive prompts read successive lines when input is
// piped rather than typed.
var stdin = bufio.NewReader(os.Stdin)

// readPassword prompts on stderr and reads without echo when stdin is a
// terminal, or one line otherwise, so the command can also be scripted.
func readPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	line, err := stdin.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// minClientLabel is what the startup log shows for the client floor.
func minClientLabel(cfg server.Config) string {
	if !cfg.HasMinClient {
		return "none"
	}
	return cfg.MinClient.String()
}

// adminLabel is what the startup log shows for the console switch.
func adminLabel(cfg server.Config) string {
	if cfg.AdminEnabled {
		return "/admin/"
	}
	return "off"
}

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func absOrSame(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
