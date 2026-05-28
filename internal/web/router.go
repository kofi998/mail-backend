package web

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"

	"github.com/inbox-theater/mail-backend/internal/auth"
	"github.com/inbox-theater/mail-backend/internal/db"
	"github.com/inbox-theater/mail-backend/internal/models"
)

//go:embed all:static
var staticFS embed.FS

var jwtSecret = []byte("🎭inbox-theater-super-secret-cryptographic-signing-key-🎭")

// TokenClaims represents stateless user session payload
type TokenClaims struct {
	UserID int       `json:"user_id"`
	Email  string    `json:"email"`
	Role   string    `json:"role"`
	Exp    time.Time `json:"exp"`
}

// GenerateToken creates secure signature
func GenerateToken(userID int, email, role string) (string, error) {
	claims := TokenClaims{
		UserID: userID,
		Email:  email,
		Role:   role,
		Exp:    time.Now().Add(24 * time.Hour),
	}

	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	payload := base64.URLEncoding.EncodeToString(claimsBytes)
	mac := hmac.New(sha256.New, jwtSecret)
	mac.Write([]byte(payload))
	signature := base64.URLEncoding.EncodeToString(mac.Sum(nil))

	return payload + "." + signature, nil
}

// VerifyToken decodes and validates signature
func VerifyToken(tokenStr string) (*TokenClaims, error) {
	parts := strings.Split(tokenStr, ".")
	if len(parts) != 2 {
		return nil, errors.New("invalid token format")
	}

	payload, signature := parts[0], parts[1]
	mac := hmac.New(sha256.New, jwtSecret)
	mac.Write([]byte(payload))
	expectedSignature := base64.URLEncoding.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(signature), []byte(expectedSignature)) {
		return nil, errors.New("invalid token signature")
	}

	claimsBytes, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		return nil, err
	}

	var claims TokenClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return nil, err
	}

	if time.Now().After(claims.Exp) {
		return nil, errors.New("token expired")
	}

	return &claims, nil
}

type contextKey string
const userContextKey contextKey = "user"

// AuthMiddleware handles both User JWT headers and Programmatic API keys
func AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var user *models.User

		// 1. Check API Key Header
		apiKey := r.Header.Get("X-API-Key")
		if apiKey != "" {
			var err error
			user, err = auth.AuthenticateAPIKey(ctx, apiKey)
			if err != nil {
				http.Error(w, "Unauthorized: Invalid API Key", http.StatusUnauthorized)
				return
			}
		} else {
			// 2. Check Bearer JWT Auth Header
			authHeader := r.Header.Get("Authorization")
			if !strings.HasPrefix(authHeader, "Bearer ") {
				http.Error(w, "Unauthorized: Missing credentials", http.StatusUnauthorized)
				return
			}
			tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
			claims, err := VerifyToken(tokenStr)
			if err != nil {
				http.Error(w, "Unauthorized: "+err.Error(), http.StatusUnauthorized)
				return
			}

			user = &models.User{
				UserID: claims.UserID,
				Email:  claims.Email,
				Role:   claims.Role,
			}
		}

		ctx = context.WithValue(ctx, userContextKey, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// GetUser extracts session details from context
func GetUser(ctx context.Context) *models.User {
	u, _ := ctx.Value(userContextKey).(*models.User)
	return u
}

// NewRouter registers and mounts chi router handlers
func NewRouter() http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	// --- Public API Routes ---
	r.Post("/api/v1/auth/login", handleLogin)

	// --- Secure API Routes ---
	r.Group(func(sr chi.Router) {
		sr.Use(AuthMiddleware)

		sr.Get("/api/v1/user/profile", handleProfile)
		sr.Patch("/api/v1/user/password", handlePasswordUpdate)
		sr.Get("/api/v1/user/api-keys", handleListAPIKeys)
		sr.Post("/api/v1/user/api-keys", handleCreateAPIKey)
		sr.Delete("/api/v1/user/api-keys/{id}", handleRevokeAPIKey)

		// Rules Engine Mappings
		sr.Get("/api/v1/rulesets", handleListRulesets)
		sr.Post("/api/v1/rulesets/rules", handleCreateRule)
		sr.Delete("/api/v1/rulesets/rules/{id}", handleDeleteRule)
		sr.Post("/api/v1/rulesets/import", handleImportRulesets)

		// Direct JSON Email Delivery Submission (SMTP Bypass)
		sr.Post("/api/v1/mail/submit", handleMailSubmit)

		// Administration Routes
		sr.Get("/api/v1/admin/stats", handleAdminStats)
		sr.Post("/api/v1/admin/users", handleAdminCreateUser)
		sr.Get("/api/v1/admin/settings", handleAdminGetSettings)
		sr.Put("/api/v1/admin/settings", handleAdminUpdateSettings)
	})

	// --- Embedded Front-End Static Web Routing ---
	fs := http.FileServer(http.FS(staticFS))
	
	r.Get("/*", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		// If requesting stylesheets or assets, serve directly
		if path == "/styles.css" || path == "/app.js" {
			r.URL.Path = "/static" + path
			fs.ServeHTTP(w, r)
			return
		}

		// Fallback everything else to index.html for Single Page UI routing
		content, err := staticFS.ReadFile("static/index.html")
		if err != nil {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(content)
	})

	return r
}

// --- Handler Implementations ---

type loginReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	user, err := auth.Authenticate(r.Context(), req.Email, req.Password)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}

	token, err := GenerateToken(user.UserID, user.Email, user.Role)
	if err != nil {
		http.Error(w, "failed to sign session token", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"token": token})
}

func handleProfile(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(u)
}

type passUpdateReq struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func handlePasswordUpdate(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	var req passUpdateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	var currentHash string
	err := db.Pool.QueryRow(ctx, "SELECT password_hash FROM users WHERE user_id = $1", u.UserID).Scan(&currentHash)
	if err != nil {
		http.Error(w, "user lookup failed", http.StatusInternalServerError)
		return
	}

	if !auth.CheckPasswordHash(req.CurrentPassword, currentHash) {
		http.Error(w, "incorrect password", http.StatusUnauthorized)
		return
	}

	newHash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		http.Error(w, "hashing failed", http.StatusInternalServerError)
		return
	}

	_, err = db.Pool.Exec(ctx, "UPDATE users SET password_hash = $1 WHERE user_id = $2", newHash, u.UserID)
	if err != nil {
		http.Error(w, "update failed", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	rows, err := db.Pool.Query(r.Context(), "SELECT key_id, name, created_at FROM api_keys WHERE user_id = $1", u.UserID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	keys := []models.APIKey{}
	for rows.Next() {
		var k models.APIKey
		if err := rows.Scan(&k.KeyID, &k.Name, &k.CreatedAt); err == nil {
			keys = append(keys, k)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(keys)
}

type apiKeyReq struct {
	Name string `json:"name"`
}

func handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	var req apiKeyReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	plaintext, hashedHex, err := auth.GenerateAPIKey()
	if err != nil {
		http.Error(w, "key generation failed", http.StatusInternalServerError)
		return
	}

	_, err = db.Pool.Exec(r.Context(), "INSERT INTO api_keys (user_id, name, key_hash) VALUES ($1, $2, $3)", u.UserID, req.Name, hashedHex)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"plaintext_key": plaintext})
}

func handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	id := chi.URLParam(r, "id")

	res, err := db.Pool.Exec(r.Context(), "DELETE FROM api_keys WHERE key_id = $1 AND user_id = $2", id, u.UserID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if res.RowsAffected() == 0 {
		http.Error(w, "key not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// --- Rules API ---

func handleListRulesets(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	ctx := r.Context()

	// Load user rulesets
	rows, err := db.Pool.Query(ctx, `
		SELECT r.rule_id, r.name, r.priority, r.match_operator 
		FROM rules r
		JOIN rulesets rs ON r.ruleset_id = rs.ruleset_id
		WHERE rs.owner_user_id = $1 AND rs.is_active = true
		ORDER BY r.priority ASC`, u.UserID)
	
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	rules := []models.Rule{}
	for rows.Next() {
		var r models.Rule
		err = rows.Scan(&r.RuleID, &r.Name, &r.Priority, &r.Operator)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Fetch conditions
		condRows, _ := db.Pool.Query(ctx, "SELECT condition_id, target_field, operator, pattern_value FROM rule_conditions WHERE rule_id = $1", r.RuleID)
		for condRows.Next() {
			var c models.RuleCondition
			if err := condRows.Scan(&c.ConditionID, &c.TargetField, &c.Operator, &c.PatternValue); err == nil {
				r.Conditions = append(r.Conditions, c)
			}
		}
		condRows.Close()

		// Fetch actions
		actRows, _ := db.Pool.Query(ctx, "SELECT action_id, action_type, action_value FROM rule_actions WHERE rule_id = $1", r.RuleID)
		for actRows.Next() {
			var a models.RuleAction
			if err := actRows.Scan(&a.ActionID, &a.ActionType, &a.ActionValue); err == nil {
				r.Actions = append(r.Actions, a)
			}
		}
		actRows.Close()

		rules = append(rules, r)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rules)
}

func handleCreateRule(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	ctx := r.Context()

	var req models.Rule
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	// 1. Verify or create User Ruleset
	var rulesetID int
	err := db.Pool.QueryRow(ctx, "SELECT ruleset_id FROM rulesets WHERE owner_user_id = $1 AND name = 'User Default Ruleset'", u.UserID).Scan(&rulesetID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = db.Pool.QueryRow(ctx, "INSERT INTO rulesets (name, owner_user_id) VALUES ('User Default Ruleset', $1) RETURNING ruleset_id", u.UserID).Scan(&rulesetID)
			if err != nil {
				http.Error(w, "failed to initialize user ruleset", http.StatusInternalServerError)
				return
			}
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	// 2. Perform Transactional Save
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback(ctx)

	var ruleID int
	err = tx.QueryRow(ctx, `
		INSERT INTO rules (ruleset_id, name, match_operator) 
		VALUES ($1, $2, $3) 
		RETURNING rule_id`, rulesetID, req.Name, req.Operator).Scan(&ruleID)
	if err != nil {
		http.Error(w, "failed to save rule config", http.StatusInternalServerError)
		return
	}

	// Insert conditions
	for _, cond := range req.Conditions {
		_, err = tx.Exec(ctx, `
			INSERT INTO rule_conditions (rule_id, target_field, operator, pattern_value) 
			VALUES ($1, $2, $3, $4)`, ruleID, cond.TargetField, cond.Operator, cond.PatternValue)
		if err != nil {
			http.Error(w, "failed to save conditions", http.StatusInternalServerError)
			return
		}
	}

	// Insert actions
	for _, act := range req.Actions {
		_, err = tx.Exec(ctx, `
			INSERT INTO rule_actions (rule_id, action_type, action_value) 
			VALUES ($1, $2, $3)`, ruleID, act.ActionType, act.ActionValue)
		if err != nil {
			http.Error(w, "failed to save actions", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(ctx); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusCreated)
}

func handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	id := chi.URLParam(r, "id")
	ctx := r.Context()

	// Ensure the rule belongs to a ruleset owned by the user
	var exists bool
	err := db.Pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM rules r 
			JOIN rulesets rs ON r.ruleset_id = rs.ruleset_id 
			WHERE r.rule_id = $1 AND rs.owner_user_id = $2
		)`, id, u.UserID).Scan(&exists)
	
	if err != nil || !exists {
		http.Error(w, "unauthorized or rule not found", http.StatusNotFound)
		return
	}

	_, err = db.Pool.Exec(ctx, "DELETE FROM rules WHERE rule_id = $1", id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleImportRulesets(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	ctx := r.Context()

	var req []models.Rule
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid rules format", http.StatusBadRequest)
		return
	}

	// 1. Resolve ruleset container
	var rulesetID int
	db.Pool.QueryRow(ctx, "SELECT ruleset_id FROM rulesets WHERE owner_user_id = $1", u.UserID).Scan(&rulesetID)
	if rulesetID == 0 {
		db.Pool.QueryRow(ctx, "INSERT INTO rulesets (name, owner_user_id) VALUES ('User Default Ruleset', $1) RETURNING ruleset_id", u.UserID).Scan(&rulesetID)
	}

	// 2. Load transactions and insert
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback(ctx)

	for _, rule := range req {
		var ruleID int
		err = tx.QueryRow(ctx, "INSERT INTO rules (ruleset_id, name, match_operator) VALUES ($1, $2, $3) RETURNING rule_id", rulesetID, rule.Name, rule.Operator).Scan(&ruleID)
		if err != nil {
			return
		}

		for _, c := range rule.Conditions {
			_, err = tx.Exec(ctx, "INSERT INTO rule_conditions (rule_id, target_field, operator, pattern_value) VALUES ($1, $2, $3, $4)", ruleID, c.TargetField, c.Operator, c.PatternValue)
			if err != nil {
				return
			}
		}

		for _, a := range rule.Actions {
			_, err = tx.Exec(ctx, "INSERT INTO rule_actions (rule_id, action_type, action_value) VALUES ($1, $2, $3)", ruleID, a.ActionType, a.ActionValue)
			if err != nil {
				return
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// --- Direct Submit API (SMTP Bypass) ---

type mailSubmitReq struct {
	From     string   `json:"from"`
	To       []string `json:"to"`
	Subject  string   `json:"subject"`
	BodyText string   `json:"body_text"`
	BodyHTML string   `json:"body_html"`
}

func handleMailSubmit(w http.ResponseWriter, r *http.Request) {
	var req mailSubmitReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid mail format", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	slog.Info("REST API Direct Mail Submission", "from", req.From, "to", req.To)

	// We simulate SMTP data write to recipient INBOX folders
	for _, rec := range req.To {
		cleanRec := strings.TrimSpace(strings.ToLower(rec))

		var userID int
		err := db.Pool.QueryRow(ctx, "SELECT user_id FROM users WHERE email = $1", cleanRec).Scan(&userID)
		if err != nil {
			continue // skip non-locals
		}

		var mailboxID int
		err = db.Pool.QueryRow(ctx, "SELECT mailbox_id FROM mailboxes WHERE owner_user_id = $1 AND name = 'INBOX'", userID).Scan(&mailboxID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				uidValidity := rand.Uint32()
				db.Pool.QueryRow(ctx, "INSERT INTO mailboxes (name, owner_user_id, uid_validity, uid_next) VALUES ('INBOX', $1, $2, 1) RETURNING mailbox_id", userID, uidValidity).Scan(&mailboxID)
			} else {
				continue
			}
		}

		// Save message
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			continue
		}
		defer tx.Rollback(ctx)

		var uid uint32
		err = tx.QueryRow(ctx, "UPDATE mailboxes SET uid_next = uid_next + 1 WHERE mailbox_id = $1 RETURNING uid_next - 1", mailboxID).Scan(&uid)
		if err != nil {
			continue
		}

		rawRFC := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\n\r\n%s", req.From, cleanRec, req.Subject, req.BodyText)
		var messageID int
		err = tx.QueryRow(ctx, `
			INSERT INTO messages (mailbox_id, uid, subject, sender, recipient, size, raw_content) 
			VALUES ($1, $2, $3, $4, $5, $6, $7) 
			RETURNING message_id`, mailboxID, uid, req.Subject, req.From, cleanRec, len(rawRFC), []byte(rawRFC)).Scan(&messageID)

		if err != nil {
			continue
		}

		if req.BodyText != "" {
			tx.Exec(ctx, "INSERT INTO message_parts (message_id, content_type, body_content) VALUES ($1, 'text/plain', $2)", messageID, req.BodyText)
		}

		if err := tx.Commit(ctx); err == nil {
			slog.Info("API delivery succeeded", "user", cleanRec, "uid", uid)
		}
	}

	w.WriteHeader(http.StatusAccepted)
}

// --- Admin Controls ---

func handleAdminStats(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	if u.Role != "admin" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	ctx := r.Context()
	var usersCount, mailboxesCount int
	var totalDBSize int64

	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM users").Scan(&usersCount)
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM mailboxes").Scan(&mailboxesCount)
	
	// Query standard pg size
	db.Pool.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&totalDBSize)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"users_count":     usersCount,
		"mailboxes_count": mailboxesCount,
		"total_db_size":   totalDBSize,
	})
}

type adminCreateUserReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

func handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	if u.Role != "admin" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	var req adminCreateUserReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid format", http.StatusBadRequest)
		return
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		http.Error(w, "hashing failed", http.StatusInternalServerError)
		return
	}

	var newUserID int
	err = db.Pool.QueryRow(r.Context(), "INSERT INTO users (email, password_hash, role) VALUES ($1, $2, $3) RETURNING user_id", req.Email, hash, req.Role).Scan(&newUserID)
	if err != nil {
		http.Error(w, "failed to insert user record", http.StatusInternalServerError)
		return
	}

	err = auth.ProvisionDefaultMailboxes(r.Context(), newUserID)
	if err != nil {
		http.Error(w, "failed to provision mailboxes: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusCreated)
}

func handleAdminGetSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var val string
	err := db.Pool.QueryRow(ctx, "SELECT setting_value FROM system_settings WHERE setting_key = 'allow_self_provisioning'").Scan(&val)
	if err != nil {
		val = "true" // default
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"allow_self_provisioning": val})
}

type adminSettingsUpdateReq struct {
	AllowSelfProvisioning string `json:"allow_self_provisioning"`
}

func handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	u := GetUser(r.Context())
	if u.Role != "admin" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	var req adminSettingsUpdateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid format", http.StatusBadRequest)
		return
	}

	_, err := db.Pool.Exec(r.Context(), `
		INSERT INTO system_settings (setting_key, setting_value) 
		VALUES ('allow_self_provisioning', $1) 
		ON CONFLICT (setting_key) DO UPDATE SET setting_value = $1`, req.AllowSelfProvisioning)
	
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}
