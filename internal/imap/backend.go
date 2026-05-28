package imap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend"
	"github.com/jackc/pgx/v5"

	"github.com/inbox-theater/mail-backend/internal/auth"
	"github.com/inbox-theater/mail-backend/internal/db"
	"github.com/inbox-theater/mail-backend/internal/models"
)

// ImapBackend implements backend.Backend and backend.BackendUpdater interfaces
type ImapBackend struct {
	updates chan backend.Update
}

func (b *ImapBackend) Updates() <-chan backend.Update {
	return b.updates
}

func (b *ImapBackend) Login(connInfo *imap.ConnInfo, username, password string) (backend.User, error) {
	ctx := context.Background()
	slog.Info("IMAP Client login attempt", "username", username)

	user, err := auth.Authenticate(ctx, username, password)
	if err != nil {
		slog.Warn("IMAP Login failed", "username", username, "error", err)
		return nil, errors.New("invalid credentials")
	}

	slog.Info("IMAP Login success", "username", username, "remote_addr", connInfo.RemoteAddr.String())
	return &ImapUser{
		User: user,
	}, nil
}

// ImapUser implements backend.User
type ImapUser struct {
	User *models.User
}

func (u *ImapUser) Username() string {
	return u.User.Email
}

func (u *ImapUser) ListMailboxes(subscribed bool) ([]backend.Mailbox, error) {
	ctx := context.Background()
	
	// Query user's private folders + team folders where they belong to the group
	query := `
		SELECT mailbox_id, name, parent_id, owner_user_id, group_id, uid_validity, uid_next 
		FROM mailboxes 
		WHERE owner_user_id = $1 
		   OR group_id IN (SELECT group_id FROM user_groups WHERE user_id = $1)`
	
	rows, err := db.Pool.Query(ctx, query, u.User.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var mboxes []backend.Mailbox
	for rows.Next() {
		var m models.Mailbox
		err = rows.Scan(&m.MailboxID, &m.Name, &m.ParentID, &m.OwnerUserID, &m.GroupID, &m.UIDValidity, &m.UIDNext)
		if err != nil {
			return nil, err
		}

		mboxes = append(mboxes, &ImapMailbox{
			Mailbox: &m,
			User:    u.User,
		})
	}

	// Always ensure INBOX exists
	hasInbox := false
	for _, mb := range mboxes {
		if strings.ToUpper(mb.Name()) == "INBOX" {
			hasInbox = true
			break
		}
	}

	if !hasInbox {
		// Initialize missing INBOX folder
		uidValidity := rand.Uint32()
		var m models.Mailbox
		err = db.Pool.QueryRow(ctx, `
			INSERT INTO mailboxes (name, owner_user_id, uid_validity, uid_next) 
			VALUES ('INBOX', $1, $2, 1) 
			RETURNING mailbox_id, name, uid_validity, uid_next`, u.User.UserID, uidValidity).Scan(&m.MailboxID, &m.Name, &m.UIDValidity, &m.UIDNext)
		if err == nil {
			mboxes = append(mboxes, &ImapMailbox{
				Mailbox: &m,
				User:    u.User,
			})
		}
	}

	return mboxes, nil
}

func (u *ImapUser) GetMailbox(name string) (backend.Mailbox, error) {
	ctx := context.Background()
	var m models.Mailbox

	// Query by name and owner scope (or authorized group scope)
	query := `
		SELECT mailbox_id, name, parent_id, owner_user_id, group_id, uid_validity, uid_next 
		FROM mailboxes 
		WHERE name = $1 AND (
			owner_user_id = $2 
			OR group_id IN (SELECT group_id FROM user_groups WHERE user_id = $2)
		)`
	
	err := db.Pool.QueryRow(ctx, query, name, u.User.UserID).Scan(&m.MailboxID, &m.Name, &m.ParentID, &m.OwnerUserID, &m.GroupID, &m.UIDValidity, &m.UIDNext)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if strings.ToUpper(name) == "INBOX" {
				// Auto-create INBOX if not found
				uidValidity := rand.Uint32()
				err = db.Pool.QueryRow(ctx, `
					INSERT INTO mailboxes (name, owner_user_id, uid_validity, uid_next) 
					VALUES ('INBOX', $1, $2, 1) 
					RETURNING mailbox_id, name, uid_validity, uid_next`, u.User.UserID, uidValidity).Scan(&m.MailboxID, &m.Name, &m.UIDValidity, &m.UIDNext)
				if err == nil {
					return &ImapMailbox{
						Mailbox: &m,
						User:    u.User,
					}, nil
				}
			}
			return nil, backend.ErrNoSuchMailbox
		}
		return nil, err
	}

	return &ImapMailbox{
		Mailbox: &m,
		User:    u.User,
	}, nil
}

func (u *ImapUser) CreateMailbox(name string) error {
	ctx := context.Background()
	uidValidity := rand.Uint32()

	_, err := db.Pool.Exec(ctx, `
		INSERT INTO mailboxes (name, owner_user_id, uid_validity, uid_next) 
		VALUES ($1, $2, $3, 1)`,
		name, u.User.UserID, uidValidity,
	)
	if err != nil {
		return err
	}
	return nil
}

func (u *ImapUser) DeleteMailbox(name string) error {
	ctx := context.Background()
	if strings.ToUpper(name) == "INBOX" {
		return fmt.Errorf("cannot delete INBOX folder")
	}

	res, err := db.Pool.Exec(ctx, `
		DELETE FROM mailboxes 
		WHERE name = $1 AND owner_user_id = $2`, name, u.User.UserID)
	if err != nil {
		return err
	}

	if res.RowsAffected() == 0 {
		return backend.ErrNoSuchMailbox
	}
	return nil
}

func (u *ImapUser) RenameMailbox(existingName, newName string) error {
	ctx := context.Background()
	if strings.ToUpper(existingName) == "INBOX" {
		return fmt.Errorf("cannot rename INBOX folder")
	}

	res, err := db.Pool.Exec(ctx, `
		UPDATE mailboxes SET name = $1 
		WHERE name = $2 AND owner_user_id = $3`, newName, existingName, u.User.UserID)
	if err != nil {
		return err
	}

	if res.RowsAffected() == 0 {
		return backend.ErrNoSuchMailbox
	}
	return nil
}

func (u *ImapUser) Logout() error {
	return nil
}

// ImapMailbox implements backend.Mailbox
type ImapMailbox struct {
	Mailbox *models.Mailbox
	User    *models.User
}

func (m *ImapMailbox) Name() string {
	return m.Mailbox.Name
}

func (m *ImapMailbox) Info() (*imap.MailboxInfo, error) {
	attrs := []string{}
	nameLower := strings.ToLower(m.Mailbox.Name)

	switch nameLower {
	case "inbox":
		attrs = append(attrs, "\\Inbox")
	case "sent", "sent messages":
		attrs = append(attrs, "\\Sent")
	case "drafts":
		attrs = append(attrs, "\\Drafts")
	case "trash", "deleted messages":
		attrs = append(attrs, "\\Trash")
	case "junk", "spam":
		attrs = append(attrs, "\\Junk")
	}

	info := &imap.MailboxInfo{
		Attributes: attrs,
		Delimiter:  "/",
		Name:       m.Mailbox.Name,
	}
	return info, nil
}

func (m *ImapMailbox) Status(items []imap.StatusItem) (*imap.MailboxStatus, error) {
	ctx := context.Background()
	status := imap.NewMailboxStatus(m.Mailbox.Name, items)
	status.UidValidity = m.Mailbox.UIDValidity

	exists, recent, uidNext, _, err := QueryMailboxState(ctx, m.Mailbox.MailboxID)
	if err != nil {
		return nil, err
	}

	status.Messages = exists
	status.Recent = recent
	status.UidNext = uidNext

	// Fetch UNSEEN messages count
	var unseen uint32
	err = db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM messages WHERE mailbox_id = $1 AND NOT ('\\Seen' = ANY(flags))", m.Mailbox.MailboxID).Scan(&unseen)
	if err == nil {
		status.Unseen = unseen
	}

	return status, nil
}

func (m *ImapMailbox) SetSubscribed(subscribed bool) error {
	return nil
}

func (m *ImapMailbox) Check() error {
	return nil
}

func (m *ImapMailbox) ListMessages(uid bool, seqset *imap.SeqSet, items []imap.FetchItem, ch chan<- *imap.Message) error {
	ctx := context.Background()

	// 1. Fetch message records belonging to this mailbox, sorted by UID ascending
	rows, err := db.Pool.Query(ctx, `
		SELECT message_id, uid, raw_message_id, subject, sender, recipient, internal_date, size, flags, custom_tags, raw_content 
		FROM messages 
		WHERE mailbox_id = $1 
		ORDER BY uid ASC`, m.Mailbox.MailboxID)
	if err != nil {
		return err
	}
	defer rows.Close()

	var allMessages []models.Message
	for rows.Next() {
		var msg models.Message
		err = rows.Scan(&msg.MessageID, &msg.UID, &msg.RawMessageID, &msg.Subject, &msg.Sender, &msg.Recipient, &msg.InternalDate, &msg.Size, &msg.Flags, &msg.CustomTags, &msg.RawContent)
		if err != nil {
			return err
		}
		allMessages = append(allMessages, msg)
	}

	// 2. Filter and write messages to output stream
	for seqNum, msg := range allMessages {
		seqVal := uint32(seqNum + 1)
		
		// Determine matching index based on whether client requested sequence numbers or UIDs
		targetVal := seqVal
		if uid {
			targetVal = msg.UID
		}

		if !seqset.Contains(targetVal) {
			continue
		}

		// Build protocol compliant imap.Message wrapper
		imapMsg := imap.NewMessage(seqVal, items)
		imapMsg.Uid = msg.UID
		imapMsg.Size = msg.Size
		imapMsg.Envelope = &imap.Envelope{
			Date:      msg.InternalDate,
			Subject:   msg.Subject,
			MessageId: msg.RawMessageID,
			From:      parseAddresses(msg.Sender),
			To:        parseAddresses(msg.Recipient),
		}
		imapMsg.InternalDate = msg.InternalDate
		imapMsg.Flags = msg.Flags

		// If body parts are requested, stream raw data
		for _, fetchItem := range items {
			if strings.HasPrefix(string(fetchItem), "BODY") {
				// Stream full raw message body
				imapMsg.Body = map[*imap.BodySectionName]imap.Literal{
					{}: bytes.NewReader(msg.RawContent),
				}
				break
			}
		}

		ch <- imapMsg
	}

	return nil
}

func (m *ImapMailbox) SearchMessages(uid bool, criteria *imap.SearchCriteria) ([]uint32, error) {
	ctx := context.Background()
	
	rows, err := db.Pool.Query(ctx, `
		SELECT uid, subject, sender, recipient, flags 
		FROM messages 
		WHERE mailbox_id = $1 
		ORDER BY uid ASC`, m.Mailbox.MailboxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var matches []uint32
	seqNum := uint32(1)

	for rows.Next() {
		var msgUID uint32
		var subject, sender, recipient string
		var flags []string
		
		err = rows.Scan(&msgUID, &subject, &sender, &recipient, &flags)
		if err != nil {
			return nil, err
		}

		matched := true
		
		// Simple, robust condition filtering covering standard client searches
		if criteria.Header != nil {
			for k, vs := range criteria.Header {
				kLower := strings.ToLower(k)
				for _, v := range vs {
					vLower := strings.ToLower(v)
					if kLower == "subject" && !strings.Contains(strings.ToLower(subject), vLower) {
						matched = false
					}
					if kLower == "from" && !strings.Contains(strings.ToLower(sender), vLower) {
						matched = false
					}
					if kLower == "to" && !strings.Contains(strings.ToLower(recipient), vLower) {
						matched = false
					}
				}
			}
		}

		if matched {
			if uid {
				matches = append(matches, msgUID)
			} else {
				matches = append(matches, seqNum)
			}
		}

		seqNum++
	}

	return matches, nil
}

func (m *ImapMailbox) CreateMessage(flags []string, date time.Time, body imap.Literal) error {
	ctx := context.Background()

	// Read full raw bytes from APPEND stream literal
	rawBytes, err := io.ReadAll(body)
	if err != nil {
		return err
	}

	// Atomically allocate sequential IMAP message UID
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var uid uint32
	err = tx.QueryRow(ctx, `
		UPDATE mailboxes 
		SET uid_next = uid_next + 1 
		WHERE mailbox_id = $1 
		RETURNING uid_next - 1`, m.Mailbox.MailboxID).Scan(&uid)
	if err != nil {
		return err
	}

	// Insert record
	_, err = tx.Exec(ctx, `
		INSERT INTO messages (mailbox_id, uid, subject, sender, recipient, internal_date, size, flags, raw_content) 
		VALUES ($1, $2, 'APPENDed Message', 'local-append', 'self', $3, $4, $5, $6)`,
		m.Mailbox.MailboxID, uid, date, len(rawBytes), flags, rawBytes,
	)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (m *ImapMailbox) UpdateMessagesFlags(uid bool, seqset *imap.SeqSet, op imap.FlagsOp, flags []string) error {
	ctx := context.Background()

	// 1. Fetch message IDs & UIDs/Sequence positions
	rows, err := db.Pool.Query(ctx, `
		SELECT message_id, uid 
		FROM messages 
		WHERE mailbox_id = $1 
		ORDER BY uid ASC`, m.Mailbox.MailboxID)
	if err != nil {
		return err
	}
	defer rows.Close()

	type msgMeta struct {
		id  int
		uid uint32
	}
	var metas []msgMeta
	for rows.Next() {
		var mm msgMeta
		if err := rows.Scan(&mm.id, &mm.uid); err == nil {
			metas = append(metas, mm)
		}
	}

	// 2. Perform updates
	for seqNum, mm := range metas {
		seqVal := uint32(seqNum + 1)
		target := seqVal
		if uid {
			target = mm.uid
		}

		if !seqset.Contains(target) {
			continue
		}

		// Update flags arrays according to operation
		switch op {
		case imap.SetFlags:
			_, err = db.Pool.Exec(ctx, "UPDATE messages SET flags = $1 WHERE message_id = $2", flags, mm.id)
		case imap.AddFlags:
			_, err = db.Pool.Exec(ctx, "UPDATE messages SET flags = ARRAY(SELECT DISTINCT UNNEST(flags || $1)) WHERE message_id = $2", flags, mm.id)
		case imap.RemoveFlags:
			_, err = db.Pool.Exec(ctx, "UPDATE messages SET flags = ARRAY(SELECT UNNEST(flags) EXCEPT SELECT UNNEST($1::varchar[])) WHERE message_id = $2", flags, mm.id)
		}

		if err != nil {
			slog.Error("Failed to update message flags in DB", "messageID", mm.id, "error", err)
		}
	}

	return nil
}

func (m *ImapMailbox) CopyMessages(uid bool, seqset *imap.SeqSet, dest string) error {
	ctx := context.Background()

	// 1. Resolve destination mailbox ID
	var destMailboxID int
	err := db.Pool.QueryRow(ctx, "SELECT mailbox_id FROM mailboxes WHERE name = $1 AND owner_user_id = $2", dest, m.User.UserID).Scan(&destMailboxID)
	if err != nil {
		return backend.ErrNoSuchMailbox
	}

	// 2. Fetch messages to copy
	rows, err := db.Pool.Query(ctx, "SELECT uid, raw_message_id, subject, sender, recipient, internal_date, size, flags, raw_content FROM messages WHERE mailbox_id = $1 ORDER BY uid ASC", m.Mailbox.MailboxID)
	if err != nil {
		return err
	}
	defer rows.Close()

	type msgRecord struct {
		rawMessageID string
		subject      string
		sender       string
		recipient    string
		internalDate time.Time
		size         uint32
		flags        []string
		rawContent   []byte
		uid          uint32
	}
	var messagesToCopy []msgRecord

	seqNum := uint32(1)
	for rows.Next() {
		var mr msgRecord
		err = rows.Scan(&mr.uid, &mr.rawMessageID, &mr.subject, &mr.sender, &mr.recipient, &mr.internalDate, &mr.size, &mr.flags, &mr.rawContent)
		if err != nil {
			return err
		}

		target := seqNum
		if uid {
			target = mr.uid
		}

		if seqset.Contains(target) {
			messagesToCopy = append(messagesToCopy, mr)
		}
		seqNum++
	}

	// 3. Atomically copy messages with assigned destination UIDs
	for _, mr := range messagesToCopy {
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)

		var destUID uint32
		err = tx.QueryRow(ctx, "UPDATE mailboxes SET uid_next = uid_next + 1 WHERE mailbox_id = $1 RETURNING uid_next - 1", destMailboxID).Scan(&destUID)
		if err != nil {
			return err
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO messages (mailbox_id, uid, raw_message_id, subject, sender, recipient, internal_date, size, flags, raw_content) 
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			destMailboxID, destUID, mr.rawMessageID, mr.subject, mr.sender, mr.recipient, mr.internalDate, mr.size, mr.flags, mr.rawContent,
		)
		if err != nil {
			return err
		}

		if err = tx.Commit(ctx); err != nil {
			return err
		}
	}

	return nil
}

func (m *ImapMailbox) Expunge() error {
	ctx := context.Background()
	// In IMAP, messages marked with '\Deleted' flag are purged upon EXPUNGE command
	_, err := db.Pool.Exec(ctx, "DELETE FROM messages WHERE mailbox_id = $1 AND '\\Deleted' = ANY(flags)", m.Mailbox.MailboxID)
	return err
}

// parseAddresses helper converts single raw strings into standard Go IMAP address arrays
func parseAddresses(addrStr string) []*imap.Address {
	clean := strings.TrimSpace(addrStr)
	parts := strings.Split(clean, "@")
	mailboxName := clean
	hostName := "local"
	if len(parts) == 2 {
		mailboxName = parts[0]
		hostName = parts[1]
	}

	return []*imap.Address{
		{
			PersonalName: "",
			AtDomainList: "",
			MailboxName:  mailboxName,
			HostName:     hostName,
		},
	}
}
