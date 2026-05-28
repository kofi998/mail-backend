package imap

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"

	"github.com/emersion/go-imap/backend"
	"github.com/emersion/go-imap/server"
)

// Server coordinates the standard sockets listners for client navigation
type Server struct {
	IMAPServer *server.Server
	Addr       string
	ctx        context.Context
	cancel     context.CancelFunc
}

// NewServer initializes structural go-imap capabilities
func NewServer(addr string) *Server {
	s := &Server{
		Addr: addr,
	}

	backendSrv := &ImapBackend{
		updates: make(chan backend.Update, 1000),
	}
	srv := server.New(backendSrv)
	srv.Addr = addr
	srv.AllowInsecureAuth = true

	// TLS Setup if certificate paths are provided
	certPath := os.Getenv("TLS_CERT_PATH")
	keyPath := os.Getenv("TLS_KEY_PATH")
	if certPath != "" && keyPath != "" {
		if cert, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
			srv.TLSConfig = &tls.Config{
				Certificates:             []tls.Certificate{cert},
				MinVersion:               tls.VersionTLS12,
				PreferServerCipherSuites: true,
				CipherSuites: []uint16{
					tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
					tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
					tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
					tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
					tls.TLS_CHACHA20_POLY1305_SHA256,
				},
			}
			slog.Info("IMAP TLS support enabled successfully (MinVersion: TLSv1.2, optimized ciphers)")
		} else {
			slog.Error("Failed to load IMAP TLS keys", "error", err)
		}
	}

	s.IMAPServer = srv
	s.ctx, s.cancel = context.WithCancel(context.Background())
	return s
}

type loggingListener struct {
	net.Listener
	serviceName string
}

func (l *loggingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err == nil {
		slog.Info(fmt.Sprintf("%s Connection request received", l.serviceName), "remote_addr", conn.RemoteAddr().String())
	}
	return conn, err
}

// Start spawns background Go threads to accept socket connections
func (s *Server) Start() error {
	slog.Info("Starting IMAP server", "addr", s.Addr)
	
	// Get the backend updates channel if backend implements BackendUpdater
	var updatesChan chan backend.Update
	if b, ok := s.IMAPServer.Backend.(*ImapBackend); ok {
		updatesChan = b.updates
	}

	// Start Postgres LISTEN sync engine in background
	StartClusterSyncEngine(s.ctx, updatesChan)

	l, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}

	wrappedListener := &loggingListener{
		Listener:    l,
		serviceName: "IMAP",
	}

	go func() {
		if err := s.IMAPServer.Serve(wrappedListener); err != nil && !strings.Contains(err.Error(), "closed") {
			slog.Error("IMAP server crashed", "error", err)
		}
	}()
	return nil
}

// Close terminates network listeners and sync engine background routines
func (s *Server) Close() error {
	slog.Info("Shutting down IMAP server")
	s.cancel()
	return s.IMAPServer.Close()
}
