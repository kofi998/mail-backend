package models

import (
	"time"
)

// User represents an authenticated account
type User struct {
	UserID       int       `json:"user_id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"` // 'admin', 'user', 'service'
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Group represents a shared workspace team
type Group struct {
	GroupID   int       `json:"group_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// UserGroup maps users to their teams
type UserGroup struct {
	UserID  int `json:"user_id"`
	GroupID int `json:"group_id"`
}

// Mailbox represents a folder holding messages
type Mailbox struct {
	MailboxID   int        `json:"mailbox_id"`
	Name        string     `json:"name"`
	ParentID    *int       `json:"parent_id,omitempty"`
	OwnerUserID *int       `json:"owner_user_id,omitempty"`
	GroupID     *int       `json:"group_id,omitempty"`
	UIDValidity uint32     `json:"uid_validity"`
	UIDNext     uint32     `json:"uid_next"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// MailboxPermission defines fine-grained sharing ACL rules
type MailboxPermission struct {
	PermissionID int    `json:"permission_id"`
	MailboxID    int    `json:"mailbox_id"`
	UserID       *int   `json:"user_id,omitempty"`
	GroupID      *int   `json:"group_id,omitempty"`
	AccessLevel  string `json:"access_level"` // 'read', 'read_write', 'admin'
}

// Message represents an email record
type Message struct {
	MessageID    int        `json:"message_id"`
	MailboxID    int        `json:"mailbox_id"`
	UID          uint32     `json:"uid"`
	RawMessageID string     `json:"raw_message_id"`
	Subject      string     `json:"subject"`
	Sender       string     `json:"sender"`
	Recipient    string     `json:"recipient"`
	InternalDate time.Time  `json:"internal_date"`
	Size         uint32     `json:"size"`
	Flags        []string   `json:"flags"`
	CustomTags   []string   `json:"custom_tags"`
	AISummary    *string    `json:"ai_summary,omitempty"`
	RawContent   []byte     `json:"-"`
}

// MessagePart holds parsed content bodies for RAG index vectors
type MessagePart struct {
	PartID      int       `json:"part_id"`
	MessageID   int       `json:"message_id"`
	ContentType string    `json:"content_type"`
	BodyContent string    `json:"body_content"`
	Embedding   []float32 `json:"embedding,omitempty"`
}

// APIKey represents custom programmatic tokens
type APIKey struct {
	KeyID     int        `json:"key_id"`
	UserID    int        `json:"user_id"`
	Name      string     `json:"name"`
	KeyHash   string     `json:"-"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// Ruleset defines a logical container of filters
type Ruleset struct {
	RulesetID   int       `json:"ruleset_id"`
	Name        string    `json:"name"`
	OwnerUserID *int      `json:"owner_user_id,omitempty"`
	GroupID     *int      `json:"group_id,omitempty"`
	IsEnforced  bool      `json:"is_enforced"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Rules       []Rule    `json:"rules,omitempty"`
}

// Rule holds conditions and targets
type Rule struct {
	RuleID     int             `json:"rule_id"`
	RulesetID  int             `json:"ruleset_id"`
	Name       string          `json:"name"`
	Priority   int             `json:"priority"`
	Operator   string          `json:"match_operator"` // 'AND', 'OR'
	IsActive   bool            `json:"is_active"`
	Conditions []RuleCondition `json:"conditions,omitempty"`
	Actions    []RuleAction    `json:"actions,omitempty"`
}

// RuleCondition determines trigger hits
type RuleCondition struct {
	ConditionID  int    `json:"condition_id"`
	RuleID       int    `json:"rule_id"`
	TargetField  string `json:"target_field"`  // 'sender', 'recipient', 'subject', 'body', 'headers'
	Operator     string `json:"operator"`      // 'contains', 'equals', 'starts_with', 'ends_with', 'matches_regex'
	PatternValue string `json:"pattern_value"`
}

// RuleAction executes internal or external behaviors
type RuleAction struct {
	ActionID   int    `json:"action_id"`
	RuleID     int    `json:"rule_id"`
	ActionType string `json:"action_type"`  // 'move_to_folder', 'add_flag', 'add_tag', 'trigger_webhook', 'ai_summary'
	ActionValue string `json:"action_value"` // JSON parameter strings (e.g. folder name, webhook URL)
}
