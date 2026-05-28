package smtp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net"
	"os"
	"strings"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
	"github.com/jackc/pgx/v5"
	"github.com/jhillyerd/enmime"

	"github.com/inbox-theater/mail-backend/internal/db"
	"github.com/inbox-theater/mail-backend/internal/rules"
)

// Server represents our SMTP receiving engine
type Server struct {
	SMTPServer *smtp.Server
	Addr       string
}

// NewServer initializes the SMTP listener
func NewServer(addr string) *Server {
	s := &Server{
		Addr: addr,
	}

	backend := &Backend{}

	srv := smtp.NewServer(backend)
	srv.Addr = addr
	srv.Domain = "localhost"
	srv.ReadTimeout = 10 * time.Second
	srv.WriteTimeout = 10 * time.Second
	srv.AllowInsecureAuth = true

	// TLS Setup if certificate paths are provided
	certPath := os.Getenv("TLS_CERT_PATH")
	keyPath := os.Getenv("TLS_KEY_PATH")
	if certPath != "" && keyPath != "" {
		if cert, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
			srv.TLSConfig = &tls.Config{
				Certificates: []tls.Certificate{cert},
			}
			slog.Info("SMTP TLS support enabled successfully")
		} else {
			slog.Error("Failed to load SMTP TLS keys", "error", err)
		}
	}

	s.SMTPServer = srv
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

// Start boots the SMTP network listener in a non-blocking goroutine
func (s *Server) Start() error {
	slog.Info("Starting SMTP server", "addr", s.Addr)
	
	l, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}

	wrappedListener := &loggingListener{
		Listener:    l,
		serviceName: "SMTP",
	}

	go func() {
		if err := s.SMTPServer.Serve(wrappedListener); err != nil && !errors.Is(err, smtp.ErrServerClosed) {
			slog.Error("SMTP server crashed", "error", err)
		}
	}()
	return nil
}

// Close gracefully terminates the SMTP server connections
func (s *Server) Close() error {
	slog.Info("Shutting down SMTP server")
	return s.SMTPServer.Close()
}

// Backend implements smtp.Backend
type Backend struct{}

// NewSession starts a new SMTP state transaction
func (b *Backend) NewSession(c *smtp.Conn) (smtp.Session, error) {
	remoteAddr := c.Conn().RemoteAddr().String()
	slog.Info("SMTP Session successfully established", "remote_addr", remoteAddr)
	return &Session{
		conn: c,
	}, nil
}

// Session represents a single SMTP state transaction
type Session struct {
	conn       *smtp.Conn
	from       string
	recipients []string
}

func (s *Session) AuthMechanisms() []string {
	return []string{"PLAIN", "LOGIN"}
}

func (s *Session) Auth(mech string) (sasl.Server, error) {
	return nil, errors.New("auth unsupported")
}

func (s *Session) Mail(from string, opts *smtp.MailOptions) error {
	slog.Debug("SMTP MAIL FROM", "sender", from)
	s.from = from
	return nil
}

func (s *Session) Rcpt(to string, opts *smtp.RcptOptions) error {
	slog.Debug("SMTP RCPT TO", "recipient", to)
	s.recipients = append(s.recipients, to)
	return nil
}

func (s *Session) Data(r io.Reader) error {
	slog.Info("SMTP DATA stream opened", "from", s.from, "recipients", s.recipients)

	// Read full raw RFC 5322 byte content
	rawBytes, err := io.ReadAll(io.LimitReader(r, 1024*1024*20))
	if err != nil {
		slog.Error("Failed to read raw email data stream", "error", err)
		return errors.New("transaction failed")
	}

	// Parse stream via enmime
	envelope, err := enmime.ReadEnvelope(strings.NewReader(string(rawBytes)))
	if err != nil {
		slog.Error("Failed to parse enmime MIME headers", "error", err)
		return errors.New("transaction failed")
	}

	subject := envelope.GetHeader("Subject")
	messageID := envelope.GetHeader("Message-ID")
	if messageID == "" {
		messageID = fmt.Sprintf("<%d.%d@mail-backend>", time.Now().UnixNano(), rand.Intn(100000))
	}

	ctx := context.Background()

	// Deliver to each local recipient registered in our database
	for _, rec := range s.recipients {
		cleanRec := strings.TrimSpace(strings.ToLower(rec))
		// Handle optional angle brackets in SMTP envelopes, e.g. <user@domain.com>
		cleanRec = strings.Trim(cleanRec, "<>")

		// 1. Locate recipient User ID
		var userID int
		err = db.Pool.QueryRow(ctx, "SELECT user_id FROM users WHERE email = $1", cleanRec).Scan(&userID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				slog.Warn("SMTP recipient address not registered locally, bouncing", "email", cleanRec)
				continue // skip non-local addresses
			}
			slog.Error("DB error looking up local user recipient", "error", err)
			continue
		}

		// 2. Fetch or create recipient INBOX mailbox
		var mailboxID int
		err = db.Pool.QueryRow(ctx, "SELECT mailbox_id FROM mailboxes WHERE owner_user_id = $1 AND name = 'INBOX'", userID).Scan(&mailboxID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				// Initialize INBOX folder on first arrival
				uidValidity := rand.Uint32()
				err = db.Pool.QueryRow(ctx, `
					INSERT INTO mailboxes (name, owner_user_id, uid_validity, uid_next) 
					VALUES ('INBOX', $1, $2, 1) 
					RETURNING mailbox_id`, userID, uidValidity).Scan(&mailboxID)
				if err != nil {
					slog.Error("Failed to auto-create user INBOX mailbox", "userID", userID, "error", err)
					continue
				}
				slog.Info("Auto-created missing user INBOX mailbox", "userID", userID, "mailboxID", mailboxID)
			} else {
				slog.Error("DB error looking up INBOX", "error", err)
				continue
			}
		}

		// 3. Atomically allocate dynamic sequential IMAP UID scoped to this mailbox
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			slog.Error("Failed to start DB message delivery txn", "error", err)
			continue
		}
		defer tx.Rollback(ctx)

		var uid uint32
		err = tx.QueryRow(ctx, `
			UPDATE mailboxes 
			SET uid_next = uid_next + 1 
			WHERE mailbox_id = $1 
			RETURNING uid_next - 1`, mailboxID).Scan(&uid)
		if err != nil {
			slog.Error("Failed to allocate atomic IMAP message UID", "mailboxID", mailboxID, "error", err)
			continue
		}

		// 4. Insert message record
		var messageIDVal int
		err = tx.QueryRow(ctx, `
			INSERT INTO messages (mailbox_id, uid, raw_message_id, subject, sender, recipient, size, raw_content) 
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) 
			RETURNING message_id`,
			mailboxID, uid, messageID, subject, s.from, cleanRec, len(rawBytes), rawBytes,
		).Scan(&messageIDVal)

		if err != nil {
			slog.Error("Failed to insert email record to database", "error", err)
			continue
		}

		// 5. Insert parsed plaintext / HTML content parts
		if envelope.Text != "" {
			_, err = tx.Exec(ctx, `
				INSERT INTO message_parts (message_id, content_type, body_content) 
				VALUES ($1, 'text/plain', $2)`, messageIDVal, envelope.Text)
			if err != nil {
				slog.Error("Failed to save parsed text/plain message body part", "error", err)
			}
		}

		if envelope.HTML != "" {
			_, err = tx.Exec(ctx, `
				INSERT INTO message_parts (message_id, content_type, body_content) 
				VALUES ($1, 'text/html', $2)`, messageIDVal, envelope.HTML)
			if err != nil {
				slog.Error("Failed to save parsed text/html message body part", "error", err)
			}
		}

		// Commit transactional delivery
		if err = tx.Commit(ctx); err != nil {
			slog.Error("Failed to commit transactional delivery to DB", "error", err)
			continue
		}

		slog.Info("Successfully delivered email to local user INBOX", "user", cleanRec, "uid", uid, "messageID", messageIDVal)

		// 6. Asynchronous Background Triggers: RAG Vectorization & Rule Execution Engine
		go func(msgID int) {
			rules.ExecuteRules(context.Background(), msgID)
		}(messageIDVal)
	}

	return nil
}

func (s *Session) Reset() {
	s.from = ""
	s.recipients = nil
}

func (s *Session) Logout() error {
	remoteAddr := s.conn.Conn().RemoteAddr().String()
	slog.Info("SMTP Session closed", "remote_addr", remoteAddr)
	return nil
}
