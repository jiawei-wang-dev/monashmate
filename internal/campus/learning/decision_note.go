package learning

import (
	"context"
	"database/sql"
)

type decisionNoteKey struct{}

type decisionNote struct {
	actor, reason string
}

func WithDecisionNote(ctx context.Context, actor, reason string) context.Context {
	return context.WithValue(ctx, decisionNoteKey{}, decisionNote{actor: actor, reason: reason})
}

func saveDecisionNote(ctx context.Context, tx *sql.Tx, id, action string) error {
	note, ok := ctx.Value(decisionNoteKey{}).(decisionNote)
	if !ok {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO campus_learning_notes (target_id,action,actor_id,reason)
		VALUES (?,?,?,?)`, id, action, note.actor, note.reason)
	return err
}
