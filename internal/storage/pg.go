package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gateway/internal/session"

	"github.com/jackc/pgx/v4"
	"github.com/jackc/pgx/v4/pgxpool"
)

// PGStore implements MessageStore, SessionStore, and RouteStore on PostgreSQL.
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore creates a new PGStore backed by a connection pool.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

// Ping checks PostgreSQL connectivity for health probes.
func (s *PGStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// ---- MessageStore ----

func (s *PGStore) SaveMessage(ctx context.Context, msg *session.Message) (string, error) {
	msg.TokenCount = session.EstimateTokens(msg.Content)
	err := s.pool.QueryRow(ctx,
		`INSERT INTO messages (session_id, user_id, role, content, token_count)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id`,
		msg.SessionID, msg.UserID, msg.Role, msg.Content, msg.TokenCount,
	).Scan(&msg.ID)
	if err != nil {
		return "", fmt.Errorf("pg: save message: %w", err)
	}
	msg.CreatedAt = time.Now()
	return msg.ID, nil
}

func (s *PGStore) GetHistory(ctx context.Context, sessionID string, maxTokens int) ([]session.Message, bool, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, session_id, user_id, role, content, token_count, created_at
		 FROM messages
		 WHERE session_id = $1
		 ORDER BY created_at DESC`, // newest first for token-based truncation
		sessionID,
	)
	if err != nil {
		return nil, false, fmt.Errorf("pg: get history: %w", err)
	}
	defer rows.Close()

	var allMessages []session.Message
	for rows.Next() {
		var m session.Message
		if err := rows.Scan(&m.ID, &m.SessionID, &m.UserID, &m.Role, &m.Content, &m.TokenCount, &m.CreatedAt); err != nil {
			return nil, false, fmt.Errorf("pg: scan message: %w", err)
		}
		allMessages = append(allMessages, m)
	}

	// Token-aware truncation: reverse to chronological, accumulate until budget met
	var selected []session.Message
	var totalTokens int
	for i := len(allMessages) - 1; i >= 0; i-- {
		totalTokens += allMessages[i].TokenCount
		if totalTokens > maxTokens && len(selected) > 0 {
			// Stop before exceeding budget, but always include at least one message.
			return selected, true, nil
		}
		selected = append(selected, allMessages[i])
	}

	return selected, false, nil
}

// ---- SessionStore ----

func (s *PGStore) CreateSession(ctx context.Context, sess *session.Session) error {
	err := s.pool.QueryRow(ctx,
		`INSERT INTO sessions (user_id, name) VALUES ($1, $2) RETURNING id, created_at, updated_at`,
		sess.UserID, sess.Name,
	).Scan(&sess.ID, &sess.CreatedAt, &sess.UpdatedAt)
	if err != nil {
		return fmt.Errorf("pg: create session: %w", err)
	}
	return nil
}

func (s *PGStore) GetSession(ctx context.Context, sessionID string) (*session.Session, error) {
	var sess session.Session
	err := s.pool.QueryRow(ctx,
		`SELECT id, user_id, name, created_at, updated_at FROM sessions WHERE id = $1`,
		sessionID,
	).Scan(&sess.ID, &sess.UserID, &sess.Name, &sess.CreatedAt, &sess.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("pg: get session: %w", err)
	}
	return &sess, nil
}

func (s *PGStore) ListSessions(ctx context.Context, userID string) ([]session.Session, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, user_id, name, created_at, updated_at FROM sessions WHERE user_id = $1 ORDER BY updated_at DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("pg: list sessions: %w", err)
	}
	defer rows.Close()

	var sessions []session.Session
	for rows.Next() {
		var sess session.Session
		if err := rows.Scan(&sess.ID, &sess.UserID, &sess.Name, &sess.CreatedAt, &sess.UpdatedAt); err != nil {
			return nil, fmt.Errorf("pg: scan session: %w", err)
		}
		sessions = append(sessions, sess)
	}
	return sessions, nil
}

func (s *PGStore) DeleteSession(ctx context.Context, sessionID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, sessionID)
	if err != nil {
		return fmt.Errorf("pg: delete session: %w", err)
	}
	return nil
}
