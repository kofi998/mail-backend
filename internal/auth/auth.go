package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	mathrand "math/rand"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/inbox-theater/mail-backend/internal/db"
	"github.com/inbox-theater/mail-backend/internal/models"
)

// HashPassword hashes a plain text password with bcrypt.
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

// CheckPasswordHash compares a plain password with its hashed version.
func CheckPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// Authenticate verifies email/password credentials and returns the User model.
func Authenticate(ctx context.Context, email, password string) (*models.User, error) {
	var u models.User
	query := `SELECT user_id, email, password_hash, role, created_at, updated_at FROM users WHERE email = $1`
	err := db.Pool.QueryRow(ctx, query, email).Scan(&u.UserID, &u.Email, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("user not found")
		}
		return nil, err
	}

	if !CheckPasswordHash(password, u.PasswordHash) {
		return nil, fmt.Errorf("invalid password")
	}

	return &u, nil
}

// GenerateAPIKey creates a plaintext API key and returns its SHA-256 hash.
// Plaintext key uses "sk_mail_" prefix followed by 48 hex characters for secure entropy.
func GenerateAPIKey() (string, string, error) {
	bytes := make([]byte, 24)
	if _, err := rand.Read(bytes); err != nil {
		return "", "", err
	}
	plaintext := "sk_mail_" + hex.EncodeToString(bytes)
	
	hash := sha256.Sum256([]byte(plaintext))
	hashedHex := hex.EncodeToString(hash[:])
	
	return plaintext, hashedHex, nil
}

// AuthenticateAPIKey verifies a plaintext API key and returns the corresponding User.
func AuthenticateAPIKey(ctx context.Context, key string) (*models.User, error) {
	if !strings.HasPrefix(key, "sk_mail_") {
		return nil, fmt.Errorf("invalid key format")
	}

	hash := sha256.Sum256([]byte(key))
	hashedHex := hex.EncodeToString(hash[:])

	var u models.User
	query := `
		SELECT u.user_id, u.email, u.role, u.created_at, u.updated_at 
		FROM users u
		JOIN api_keys k ON u.user_id = k.user_id
		WHERE k.key_hash = $1 AND (k.expires_at IS NULL OR k.expires_at > NOW())`
	
	err := db.Pool.QueryRow(ctx, query, hashedHex).Scan(&u.UserID, &u.Email, &u.Role, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("invalid or expired API key")
		}
		return nil, err
	}

	return &u, nil
}

// HasMailboxAccess checks if a user has permissions to access a specific mailbox.
func HasMailboxAccess(ctx context.Context, userID int, mailboxID int, reqAccess string) (bool, error) {
	// If the user is an admin, they have global access
	var role string
	err := db.Pool.QueryRow(ctx, "SELECT role FROM users WHERE user_id = $1", userID).Scan(&role)
	if err != nil {
		return false, err
	}
	if role == "admin" {
		return true, nil
	}

	var ownerID *int
	var groupID *int
	query := "SELECT owner_user_id, group_id FROM mailboxes WHERE mailbox_id = $1"
	err = db.Pool.QueryRow(ctx, query, mailboxID).Scan(&ownerID, &groupID)
	if err != nil {
		return false, err
	}

	// 1. Individual mailbox check
	if ownerID != nil {
		return *ownerID == userID, nil
	}

	// 2. Group mailbox check
	if groupID != nil {
		// Check if user belongs to the group
		var belongs bool
		err = db.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM user_groups WHERE user_id = $1 AND group_id = $2)", userID, *groupID).Scan(&belongs)
		if err != nil {
			return false, err
		}
		if belongs {
			// If they belong to the group, check ACL overrides in mailbox_permissions if present
			var level string
			err = db.Pool.QueryRow(ctx, `
				SELECT access_level FROM mailbox_permissions 
				WHERE mailbox_id = $1 AND (user_id = $2 OR group_id = $3)
				ORDER BY access_level DESC LIMIT 1`, mailboxID, userID, *groupID).Scan(&level)
			
			if err != nil {
				if err == pgx.ErrNoRows {
					// Default access for team members is read_write
					return true, nil
				}
				return false, err
			}

			if reqAccess == "read_write" || reqAccess == "admin" {
				return level == "read_write" || level == "admin", nil
			}
			return true, nil // read-only is allowed for members
		}
	}

	return false, nil
}

// ProvisionDefaultMailboxes auto-creates and auto-subscribes standard SPECIAL-USE folders for a new user
func ProvisionDefaultMailboxes(ctx context.Context, userID int) error {
	folders := []string{"INBOX", "Sent", "Drafts", "Trash", "Junk"}
	for _, folder := range folders {
		uidValidity := mathrand.Uint32()
		var exists bool
		err := db.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM mailboxes WHERE owner_user_id = $1 AND name = $2)", userID, folder).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			_, err = db.Pool.Exec(ctx, `
				INSERT INTO mailboxes (name, owner_user_id, uid_validity, uid_next) 
				VALUES ($1, $2, $3, 1)`,
				folder, userID, uidValidity,
			)
			if err != nil {
				return err
			}
		}
	}
	return nil
}
