-- 001: Core schema — sessions, messages, route_bindings.
-- Single source of truth: route_bindings is the only place for session↔instance mapping.
-- sessions table does NOT have an instance_id column (avoids dual-write inconsistency).

CREATE EXTENSION IF NOT EXISTS vector;

-- Sessions: user conversation sessions.
CREATE TABLE IF NOT EXISTS sessions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     TEXT NOT NULL,
    name        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_sessions_user_id ON sessions(user_id);

-- Messages: individual chat messages within a session.
CREATE TABLE IF NOT EXISTS messages (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id  UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    user_id     TEXT NOT NULL,
    role        TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content     TEXT NOT NULL,
    token_count INT NOT NULL DEFAULT 0,
    -- Phase 3: semantic search via pgvector. Nullable until Phase 3.
    embedding   vector(1536),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_messages_session_id ON messages(session_id);
CREATE INDEX idx_messages_session_created ON messages(session_id, created_at DESC);

-- Route bindings: session→OpenClaw instance mapping.
-- This is the SINGLE source of truth for routing. sessions table has no instance_id.
-- ON CONFLICT DO UPDATE with failover_seq increment supports re-bind during failover.
CREATE TABLE IF NOT EXISTS route_bindings (
    session_id   UUID PRIMARY KEY,
    instance_id  TEXT NOT NULL,
    failover_seq INT NOT NULL DEFAULT 0,
    bound_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_route_bindings_instance ON route_bindings(instance_id);

-- Updated_at trigger for sessions.
CREATE OR REPLACE FUNCTION update_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER sessions_updated_at
    BEFORE UPDATE ON sessions
    FOR EACH ROW EXECUTE FUNCTION update_updated_at();
