// Seeds labelled learning artifacts from actual preview traces.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := mysql.ParseDSN(os.Getenv("WATCHOPS_MYSQL_DSN"))
	if err != nil || cfg.Net != "tcp" || cfg.Addr != "127.0.0.1:3306" ||
		cfg.DBName != "watchops_monashmate_publish_acceptance_test" {
		return fmt.Errorf("local publication acceptance database required")
	}
	cfg.ParseTime = true
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	store, err := learning.NewMySQLStore(db)
	if err != nil {
		return err
	}
	service, err := learning.NewService(store, nil)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	student := auth.Principal{UserID: "preview_student", Role: auth.RoleStudent}
	for _, item := range []struct{ query, comment, proposal string }{
		{"How can I order an academic transcript?", "Preview sample: the official transcript source was helpful.", ""},
		{"Can I borrow books from the library?", "Preview sample: check whether the answer distinguishes membership and borrowing limits.", "Preview: verify library borrowing details"},
		{"What compulsory modules must graduate research students complete?", "Preview sample: check the citation when verification needs human review.", "Preview: improve graduate research citation verification"},
	} {
		var trace, response string
		err := db.QueryRowContext(ctx, `SELECT id,response_id FROM campus_business_traces
			WHERE user_id=? AND query_text=? AND status IN ('completed','hitl')
			ORDER BY started_at DESC LIMIT 1`, student.UserID, item.query).Scan(&trace, &response)
		if err != nil {
			return fmt.Errorf("find preview trace: %w", err)
		}
		var feedbackID string
		err = db.QueryRowContext(ctx, "SELECT id FROM campus_feedback WHERE trace_id=? AND comment=? LIMIT 1", trace, item.comment).Scan(&feedbackID)
		if err == sql.ErrNoRows {
			input := learning.FeedbackInput{TraceID: trace, ResponseID: response, Comment: item.comment, Type: learning.FeedbackHelpful}
			if item.proposal != "" {
				input.Type, input.Reason = learning.FeedbackNotHelpful, learning.ReasonIncomplete
			}
			feedback, _, err := service.CreateFeedback(ctx, student, input, learning.AttributionSignals{GeneratedClaimWrong: item.proposal != ""})
			if err != nil {
				return err
			}
			feedbackID = feedback.ID
		} else if err != nil {
			return err
		}
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM campus_replay_cases WHERE source_trace_id=? AND suite_name='preview-demo'", trace).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			if _, err := service.CreateReplayFromTrace(ctx, student, trace, "preview-demo", learning.ReplayCurrentPolicy); err != nil {
				return err
			}
		}
		if item.proposal != "" {
			if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM campus_strategy_candidates WHERE source_feedback_id=?", feedbackID).Scan(&count); err != nil {
				return err
			}
			if count == 0 {
				if _, err := service.CreateCandidateFromFeedback(ctx, student, feedbackID, "preview-demo-v1", "preview-demo", item.proposal); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
