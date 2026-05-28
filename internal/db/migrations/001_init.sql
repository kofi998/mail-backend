-- Enable pgvector extension for RAG search
CREATE EXTENSION IF NOT EXISTS vector;

-- 1. Users Table
CREATE TABLE IF NOT EXISTS users (
    user_id SERIAL PRIMARY KEY,
    email VARCHAR(255) UNIQUE NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    role VARCHAR(50) NOT NULL DEFAULT 'user', -- 'admin', 'user', 'service'
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- 2. Groups Table (Teams)
CREATE TABLE IF NOT EXISTS groups (
    group_id SERIAL PRIMARY KEY,
    name VARCHAR(100) UNIQUE NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- 3. User-Group Junction (RBAC memberships)
CREATE TABLE IF NOT EXISTS user_groups (
    user_id INTEGER REFERENCES users(user_id) ON DELETE CASCADE,
    group_id INTEGER REFERENCES groups(group_id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, group_id)
);

-- 4. Mailboxes Table (Supports individual, nested, and group folders)
CREATE TABLE IF NOT EXISTS mailboxes (
    mailbox_id SERIAL PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    parent_id INTEGER REFERENCES mailboxes(mailbox_id) ON DELETE CASCADE,
    owner_user_id INTEGER REFERENCES users(user_id) ON DELETE CASCADE,
    group_id INTEGER REFERENCES groups(group_id) ON DELETE CASCADE,
    
    -- IMAP variables
    uid_validity INTEGER NOT NULL,
    uid_next INTEGER NOT NULL DEFAULT 1,
    
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    
    CONSTRAINT chk_mailbox_owner_exclusivity CHECK (
        (owner_user_id IS NOT NULL AND group_id IS NULL) OR
        (owner_user_id IS NULL AND group_id IS NOT NULL)
    ),
    UNIQUE (name, owner_user_id),
    UNIQUE (name, group_id)
);

-- 5. Mailbox Permissions (ACL)
CREATE TABLE IF NOT EXISTS mailbox_permissions (
    permission_id SERIAL PRIMARY KEY,
    mailbox_id INTEGER NOT NULL REFERENCES mailboxes(mailbox_id) ON DELETE CASCADE,
    user_id INTEGER REFERENCES users(user_id) ON DELETE CASCADE,
    group_id INTEGER REFERENCES groups(group_id) ON DELETE CASCADE,
    access_level VARCHAR(50) NOT NULL DEFAULT 'read_write', -- 'read', 'read_write', 'admin'
    
    CONSTRAINT chk_permission_target CHECK (
        (user_id IS NOT NULL AND group_id IS NULL) OR
        (user_id IS NULL AND group_id IS NOT NULL)
    ),
    UNIQUE (mailbox_id, user_id),
    UNIQUE (mailbox_id, group_id)
);

-- 6. Messages Table (Metadata and envelope indexes)
CREATE TABLE IF NOT EXISTS messages (
    message_id SERIAL PRIMARY KEY,
    mailbox_id INTEGER NOT NULL REFERENCES mailboxes(mailbox_id) ON DELETE CASCADE,
    uid INTEGER NOT NULL,
    raw_message_id VARCHAR(255),
    
    subject TEXT,
    sender VARCHAR(255),
    recipient VARCHAR(255),
    
    internal_date TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    size INTEGER NOT NULL,
    flags VARCHAR(100)[] DEFAULT '{}',
    custom_tags VARCHAR(100)[] DEFAULT '{}',
    ai_summary TEXT,
    
    raw_content BYTEA NOT NULL,
    
    UNIQUE (mailbox_id, uid)
);

-- 7. Message Text and Embeddings
CREATE TABLE IF NOT EXISTS message_parts (
    part_id SERIAL PRIMARY KEY,
    message_id INTEGER NOT NULL REFERENCES messages(message_id) ON DELETE CASCADE,
    content_type VARCHAR(100) NOT NULL, -- 'text/plain', 'text/html'
    body_content TEXT NOT NULL,
    embedding VECTOR(1536) -- Matches standard Gemini embedding structures (e.g. text-embedding-3-small or text-embedding-004)
);

-- 8. Team Mailbox Shared Seen Flags
CREATE TABLE IF NOT EXISTS team_mailbox_seen_states (
    message_id INTEGER NOT NULL REFERENCES messages(message_id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    PRIMARY KEY (message_id, user_id)
);

-- 9. API Keys
CREATE TABLE IF NOT EXISTS api_keys (
    key_id SERIAL PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    name VARCHAR(100) NOT NULL,
    key_hash VARCHAR(64) NOT NULL UNIQUE, -- SHA-256 hash of plaintext key
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMP WITH TIME ZONE
);

-- 10. Global Configuration / Operational Settings
CREATE TABLE IF NOT EXISTS system_settings (
    setting_key VARCHAR(100) PRIMARY KEY,
    setting_value VARCHAR(255) NOT NULL,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Seed defaults: allow user self-registration by default
INSERT INTO system_settings (setting_key, setting_value)
VALUES ('allow_self_provisioning', 'true')
ON CONFLICT (setting_key) DO NOTHING;

-- 11. Rulesets Table
CREATE TABLE IF NOT EXISTS rulesets (
    ruleset_id SERIAL PRIMARY KEY,
    name VARCHAR(150) NOT NULL,
    owner_user_id INTEGER REFERENCES users(user_id) ON DELETE CASCADE,
    group_id INTEGER REFERENCES groups(group_id) ON DELETE CASCADE,
    
    is_enforced BOOLEAN NOT NULL DEFAULT false, -- Set true by admins to mandate rule execution globally
    is_active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    
    CONSTRAINT chk_ruleset_scope CHECK (
        (owner_user_id IS NOT NULL AND group_id IS NULL) OR
        (owner_user_id IS NULL AND group_id IS NOT NULL) OR
        (owner_user_id IS NULL AND group_id IS NULL)
    )
);

-- 12. Rules Table
CREATE TABLE IF NOT EXISTS rules (
    rule_id SERIAL PRIMARY KEY,
    ruleset_id INTEGER NOT NULL REFERENCES rulesets(ruleset_id) ON DELETE CASCADE,
    name VARCHAR(150) NOT NULL,
    priority INTEGER NOT NULL DEFAULT 0,
    match_operator VARCHAR(10) NOT NULL DEFAULT 'AND', -- 'AND', 'OR'
    is_active BOOLEAN NOT NULL DEFAULT true
);

-- 13. Rule Conditions
CREATE TABLE IF NOT EXISTS rule_conditions (
    condition_id SERIAL PRIMARY KEY,
    rule_id INTEGER NOT NULL REFERENCES rules(rule_id) ON DELETE CASCADE,
    target_field VARCHAR(50) NOT NULL, -- 'sender', 'recipient', 'subject', 'body', 'headers'
    operator VARCHAR(50) NOT NULL, -- 'contains', 'equals', 'starts_with', 'ends_with', 'matches_regex'
    pattern_value TEXT NOT NULL
);

-- 14. Rule Actions
CREATE TABLE IF NOT EXISTS rule_actions (
    action_id SERIAL PRIMARY KEY,
    rule_id INTEGER NOT NULL REFERENCES rules(rule_id) ON DELETE CASCADE,
    action_type VARCHAR(50) NOT NULL, -- 'move_to_folder', 'add_flag', 'add_tag', 'trigger_webhook', 'ai_summary'
    action_value TEXT NOT NULL
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_mailboxes_owner ON mailboxes(owner_user_id);
CREATE INDEX IF NOT EXISTS idx_mailboxes_group ON mailboxes(group_id);
CREATE INDEX IF NOT EXISTS idx_messages_mailbox_uid ON messages(mailbox_id, uid);
CREATE INDEX IF NOT EXISTS idx_messages_sender ON messages(sender);
CREATE INDEX IF NOT EXISTS idx_message_parts_embedding ON message_parts USING hnsw (embedding vector_cosine_ops);
CREATE INDEX IF NOT EXISTS idx_rules_priority ON rules(priority);

-- trigger mechanism for LISTEN/NOTIFY
CREATE OR REPLACE FUNCTION notify_mailbox_update()
RETURNS TRIGGER AS $$
DECLARE
    payload JSONB;
    payload_text TEXT;
BEGIN
    payload = jsonb_build_object(
        'mailbox_id', NEW.mailbox_id,
        'uid', NEW.uid,
        'event', TG_OP
    );
    payload_text = payload::text;
    PERFORM pg_notify('mailbox_updates', payload_text);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE TRIGGER trg_messages_update
AFTER INSERT OR UPDATE OR DELETE ON messages
FOR EACH ROW EXECUTE FUNCTION notify_mailbox_update();
