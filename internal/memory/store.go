package memory

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"desk/internal/domain"
)

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) History(ctx context.Context, subject string, before int64, limit int) ([]Message, int64, error) {
	messages := []Message{}
	rows, err := s.db.QueryContext(ctx, `SELECT id,role,body,at,d.data FROM messages LEFT JOIN message_details d ON d.message_id=messages.id WHERE subject=? AND id < ? ORDER BY id DESC LIMIT ?`, subject, before, limit+1)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Role, &m.Text, &m.At, &m.Details); err != nil {
			return nil, 0, err
		}
		messages = append(messages, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var cursor int64
	if len(messages) > limit {
		messages = messages[:limit]
		cursor = messages[limit-1].ID
	}
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	return messages, cursor, nil
}

func (s *Store) State(ctx context.Context, subject string, limit int) (State, error) {
	state := State{Entries: []Entry{}, Preferences: Preferences{Skill: "coach"}}
	var err error
	state.Messages, state.Before, err = s.History(ctx, subject, 1<<63-1, limit)
	if err != nil {
		return state, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT skill,instruction FROM preferences WHERE subject=?`, subject).Scan(&state.Preferences.Skill, &state.Preferences.Instruction)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return state, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,kind,body,due,subject,status FROM entries WHERE subject=? OR subject='' ORDER BY id DESC`, subject)
	if err != nil {
		return state, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Kind, &e.Text, &e.Date, &e.Scope, &e.Status); err != nil {
			return state, err
		}
		if e.Scope == "" {
			e.Scope = "shared"
		} else {
			e.Scope = "subject"
		}
		state.Entries = append(state.Entries, e)
	}
	return state, rows.Err()
}

func (s *Store) SavePreferences(ctx context.Context, subject string, p Preferences) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO preferences(subject,skill,instruction) VALUES(?,?,?) ON CONFLICT(subject) DO UPDATE SET skill=excluded.skill,instruction=excluded.instruction`, subject, p.Skill, p.Instruction)
	return err
}

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s *Store) AddEntry(ctx context.Context, subject string, e Entry) error {
	e.Status, e.Text = "active", strings.TrimSpace(e.Text)
	if !e.Valid() {
		return domain.InvalidInput("请填写有效内容，预约需要日期")
	}
	return addEntry(ctx, s.db, subject, e)
}

func addEntry(ctx context.Context, db executor, subject string, e Entry) error {
	if e.Scope == "shared" {
		subject = ""
	}
	_, err := db.ExecContext(ctx, `INSERT INTO entries(subject,kind,body,due,status) VALUES(?,?,?,?,?)`, subject, e.Kind, e.Text, e.Date, e.Status)
	return err
}

func (s *Store) ChangeEntry(ctx context.Context, subject string, id int64, action string) error {
	if id <= 0 {
		return domain.InvalidInput("操作无效")
	}
	var r sql.Result
	var err error
	switch action {
	case "accept":
		r, err = s.db.ExecContext(ctx, `UPDATE entries SET status='active' WHERE id=? AND (subject=? OR subject='') AND status='pending'`, id, subject)
	case "done":
		r, err = s.db.ExecContext(ctx, `UPDATE entries SET status='done' WHERE id=? AND subject=? AND kind='plan' AND status='active'`, id, subject)
	case "delete":
		r, err = s.db.ExecContext(ctx, `DELETE FROM entries WHERE id=? AND (subject=? OR subject='')`, id, subject)
	default:
		return domain.InvalidInput("操作无效")
	}
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err == nil && n == 0 {
		return domain.ErrMissing
	}
	return err
}

// SaveTurn commits the message pair and any pending suggestions atomically.
func (s *Store) SaveTurn(ctx context.Context, subject, question, answer string, entries []Entry) error {
	return s.SaveTurnWith(ctx, subject, question, answer, func(tx *sql.Tx, _ int64) ([]byte, error) {
		for _, e := range entries {
			if err := addEntry(ctx, tx, subject, e); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
}

// ReplyDetails is always scoped to the caller's verified conversation.
func (s *Store) ReplyDetails(ctx context.Context, subject string, id int64) ([]byte, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT d.data FROM message_details d JOIN messages m ON m.id=d.message_id WHERE m.subject=? AND m.role='assistant' AND m.id=?`, subject, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrMissing
	}
	return data, err
}

// UpdateReplyDetails appends local conversation metadata without rewriting the
// message. Compare the original blob so a concurrent update cannot be lost.
func (s *Store) UpdateReplyDetails(ctx context.Context, subject string, id int64, before, after []byte) error {
	res, err := s.db.ExecContext(ctx, `UPDATE message_details SET data=? WHERE message_id=? AND data=?
		AND EXISTS (SELECT 1 FROM messages WHERE id=? AND subject=? AND role='assistant')`, after, id, before, id, subject)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return domain.InvalidInput("对话已变化，请重新打开。")
	}
	return nil
}

// SaveTurnWith keeps the chat and its verified effects in a single transaction.
// The caller finishes all network and document work before entering it.
func (s *Store) SaveTurnWith(ctx context.Context, subject, question, answer string, effect func(*sql.Tx, int64) ([]byte, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at := time.Now().UTC().Format(time.RFC3339)
	pair, err := tx.ExecContext(ctx, `INSERT INTO messages(subject,role,body,at) VALUES(?,'user',?,?),(?,'assistant',?,?)`, subject, question, at, subject, answer, at)
	if err != nil {
		return err
	}
	assistant, err := pair.LastInsertId()
	if err != nil {
		return err
	}
	details, err := effect(tx, assistant)
	if err != nil {
		return err
	}
	if len(details) > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO message_details(message_id,data) VALUES(?,?)`, assistant, details); err != nil {
			return err
		}
	}
	return tx.Commit()
}
