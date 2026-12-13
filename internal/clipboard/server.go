package clipboard

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/EstebanForge/construct-cli/internal/logs"
)

// Server represents the clipboard server
type Server struct {
	Port     int
	Token    string
	URL      string
	listener net.Listener
}

const (
	serverReadTimeout  = 15 * time.Second
	serverWriteTimeout = 15 * time.Second
	serverIdleTimeout  = 30 * time.Second
)

// StartServer is the Docker-path constructor: all-interfaces bind (the
// Linux host-gateway is the bridge IP) and an OS-random port. Under msb use
// StartServerOn with a ListenInBridgeBand listener instead: msb egress
// rules are create-time-only and reach only the bridge band.
func StartServer(host string) (*Server, error) {
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		return nil, fmt.Errorf("failed to start listener: %w", err)
	}
	return StartServerOn(listener, host)
}

// StartServerOn serves /paste on an existing listener; urlHost is the
// hostname guests use to reach it. Every request needs the fresh token.
func StartServerOn(listener net.Listener, urlHost string) (*Server, error) {
	if listener == nil {
		return nil, fmt.Errorf("clipboard: nil listener")
	}

	// Generate random token
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("failed to generate token: %w", err)
	}
	token := hex.EncodeToString(tokenBytes)

	port := listener.Addr().(*net.TCPAddr).Port

	// Determine URL host (default to host.docker.internal).
	if urlHost == "" {
		urlHost = "host.docker.internal"
	}
	url := fmt.Sprintf("http://%s:%d", urlHost, port)

	server := &Server{
		Port:     port,
		Token:    token,
		URL:      url,
		listener: listener,
	}

	logf("[server] started on port %d (url=%s)\n", port, url)

	// Start serving in background
	go server.serve()

	return server, nil
}

// Stop stops the clipboard server.
func (s *Server) Stop() {
	if s.listener != nil {
		_ = s.listener.Close() //nolint:errcheck
	}
}

func (s *Server) serve() {
	mux := http.NewServeMux()
	mux.HandleFunc("/paste", s.handlePaste)

	server := &http.Server{
		Handler:      mux,
		ReadTimeout:  serverReadTimeout,
		WriteTimeout: serverWriteTimeout,
		IdleTimeout:  serverIdleTimeout,
	}

	// We use the existing listener
	if err := server.Serve(s.listener); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, http.ErrServerClosed) {
		logf("[Clipboard Server] serve error: %v\n", err)
	}
}

func (s *Server) handlePaste(w http.ResponseWriter, r *http.Request) {
	dbgf("[server] request from %s\n", r.RemoteAddr)

	// Verify token
	if r.Header.Get("X-Construct-Clip-Token") != s.Token {
		logf("[server] unauthorized request from %s (invalid token)\n", r.RemoteAddr)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	contentType := r.URL.Query().Get("type")

	if contentType == "text/plain" || contentType == "" {
		data, err := GetText()
		if err != nil {
			logf("[server] GetText error: %v\n", err)
			if err == ErrNoText {
				http.Error(w, "No text in clipboard", http.StatusNotFound)
			} else {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
		dbgf("[server] serving %d bytes of text\n", len(data))
		w.Header().Set("Content-Type", "text/plain")
		if _, err := w.Write(data); err != nil {
			logf("[server] write text error: %v\n", err)
		}
		return
	}

	// Get image from host clipboard
	data, err := GetImage()
	if err != nil {
		logf("[server] GetImage error: %v\n", err)
		if err == ErrNoImage {
			http.Error(w, "No image in clipboard", http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	logf("[server] serving image: %d bytes to %s\n", len(data), r.RemoteAddr)
	w.Header().Set("Content-Type", "image/png")
	if _, err := w.Write(data); err != nil {
		logf("[server] write image error: %v\n", err)
	}
}

// logf writes to the clipboard server log.
// Errors and request summaries are always written; verbose detail requires CONSTRUCT_DEBUG=1.
func logf(format string, args ...any) {
	logDir := os.Getenv("HOME") + "/.config/construct-cli/logs"
	_ = os.MkdirAll(logDir, 0755) //nolint:errcheck

	logFile := logDir + "/clipboard_server.log"
	logs.RotateIfLarge(logFile, logs.MaxLogBytes)
	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }() //nolint:errcheck

	timestamp := time.Now().Format("2006-01-02 15:04:05")
	_, _ = fmt.Fprintf(f, "[%s] ", timestamp) //nolint:errcheck
	_, _ = fmt.Fprintf(f, format, args...)    //nolint:errcheck
}

// dbgf writes verbose detail only when CONSTRUCT_DEBUG=1.
func dbgf(format string, args ...any) {
	if os.Getenv("CONSTRUCT_DEBUG") != "1" {
		return
	}
	logf(format, args...)
}
