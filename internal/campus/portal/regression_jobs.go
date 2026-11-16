package portal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

const regressionJobLock = "monashmate_release_regression_worker_v1"

type RegressionJob struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	RunID     string `json:"run_id,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	Attempts  int    `json:"attempts"`
}

func (s *Service) regressionConfigurationHash() string {
	value := struct {
		LLM       any
		Retrieval any
		Embedding any
		Rerank    any
		Index     string
		Memory    any
		Versions  any
		Strategy  string
	}{s.cfg.LLM, s.cfg.CampusRetrieval, s.cfg.Embedding, s.cfg.Rerank, s.cfg.CampusPublishing.IndexName, s.cfg.CampusMemory, campusgraph.DefaultStrategyVersions(), excerptStrategy}
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (s *Service) enqueueRegression(ctx context.Context, candidate learning.StrategyCandidate) (RegressionJob, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RegressionJob{}, err
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM campus_strategy_candidates WHERE id=? FOR UPDATE", candidate.ID).Scan(&status); err != nil {
		return RegressionJob{}, err
	}
	if status != string(learning.CandidatePending) && status != string(learning.CandidateReviewReady) {
		return RegressionJob{}, learning.ErrReviewConflict
	}
	var existing RegressionJob
	err = tx.QueryRowContext(ctx, "SELECT id,status,COALESCE(run_id,''),error_code,attempts FROM campus_regression_jobs WHERE candidate_id=?", candidate.ID).
		Scan(&existing.ID, &existing.Status, &existing.RunID, &existing.ErrorCode, &existing.Attempts)
	if err == nil && (existing.Status == "queued" || existing.Status == "running") {
		return existing, tx.Commit()
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return RegressionJob{}, err
	}
	id := fmt.Sprintf("job_%x", sha256.Sum256([]byte(candidate.ID+time.Now().UTC().String())))[:36]
	_, err = tx.ExecContext(ctx, `INSERT INTO campus_regression_jobs
		(id,candidate_id,configuration_sha256,status,created_at,updated_at)
		VALUES (?,?,?,'queued',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))
		ON DUPLICATE KEY UPDATE id=VALUES(id),configuration_sha256=VALUES(configuration_sha256),
		status='queued',attempts=0,run_id=NULL,error_code='',created_at=UTC_TIMESTAMP(6),updated_at=UTC_TIMESTAMP(6)`,
		id, candidate.ID, s.regressionConfigurationHash())
	if err != nil {
		return RegressionJob{}, err
	}
	return RegressionJob{ID: id, Status: "queued"}, tx.Commit()
}

func (s *Service) RunRegressionJobs(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.regressionJobTick(ctx); err != nil && ctx.Err() == nil {
			logger.Warn("Campus regression job worker unavailable")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// The connection-scoped lock is held throughout execution. A process exit
// releases it, allowing the next worker to recover the persisted running job.
func (s *Service) regressionJobTick(ctx context.Context) error {
	if s.replay == nil || !s.regressionMu.TryLock() {
		return nil
	}
	defer s.regressionMu.Unlock()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var acquired sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", regressionJobLock).Scan(&acquired); err != nil {
		return err
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		return nil
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var released sql.NullInt64
		if err := conn.QueryRowContext(cleanup, "SELECT RELEASE_LOCK(?)", regressionJobLock).Scan(&released); err != nil || !released.Valid || released.Int64 != 1 {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	var job RegressionJob
	var candidateID, configuration string
	err = conn.QueryRowContext(ctx, `SELECT id,candidate_id,configuration_sha256,status,attempts
		FROM campus_regression_jobs WHERE status IN ('running','queued') ORDER BY created_at,id LIMIT 1`).
		Scan(&job.ID, &candidateID, &configuration, &job.Status, &job.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	finish := func(code, runID string) error {
		status := "completed"
		if code != "" {
			status = "failed"
		}
		_, err := conn.ExecContext(ctx, `UPDATE campus_regression_jobs SET status=?,error_code=?,run_id=NULLIF(?,''),updated_at=UTC_TIMESTAMP(6) WHERE id=? AND attempts=?`,
			status, code, runID, job.ID, job.Attempts)
		return err
	}
	if configuration != s.regressionConfigurationHash() {
		return finish("configuration_changed", "")
	}
	var completedRun string
	err = conn.QueryRowContext(ctx, `SELECT id FROM campus_regression_runs WHERE candidate_id=? AND status='completed'
		AND suite_name=? AND JSON_UNQUOTE(JSON_EXTRACT(model_config,'$.job_id'))=?
		AND JSON_UNQUOTE(JSON_EXTRACT(model_config,'$.configuration_sha256'))=?
		ORDER BY started_at DESC,id DESC LIMIT 1`, candidateID, learning.ReleaseSuite, job.ID, configuration).Scan(&completedRun)
	if err == nil {
		return finish("", completedRun)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if job.Attempts >= 3 {
		return finish("interrupted_attempts_exhausted", "")
	}
	if _, err := conn.ExecContext(ctx, `UPDATE campus_regression_jobs SET status='running',attempts=attempts+1,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, job.ID); err != nil {
		return err
	}
	job.Attempts++
	runCtx, cancel := context.WithTimeout(ctx, releaseRunTimeout)
	defer cancel()
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				probeCtx, stop := context.WithTimeout(runCtx, 2*time.Second)
				var owns sql.NullInt64
				err := conn.QueryRowContext(probeCtx, "SELECT IS_USED_LOCK(?)=CONNECTION_ID()", regressionJobLock).Scan(&owns)
				stop()
				if err != nil || !owns.Valid || owns.Int64 != 1 {
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-heartbeatDone }()
	store, err := learning.NewMySQLStore(s.db)
	if err != nil {
		return err
	}
	candidate, err := store.GetCandidate(runCtx, candidateID)
	if err != nil {
		return finish("candidate_unavailable", "")
	}
	if candidate.Status != learning.CandidatePending && candidate.Status != learning.CandidateReviewReady {
		return finish("candidate_not_runnable", "")
	}
	if candidate.ConfigurationRef != excerptStrategy {
		return finish("unsupported_candidate", "")
	}
	// Interrupted attempts are retained as failed runs, never mistaken for an active job.
	if _, err := conn.ExecContext(ctx, `UPDATE campus_regression_runs SET status='failed',passed=FALSE,completed_at=UTC_TIMESTAMP(6)
		WHERE candidate_id=? AND suite_name=? AND status='running' AND JSON_UNQUOTE(JSON_EXTRACT(model_config,'$.job_id'))=?`, candidate.ID, learning.ReleaseSuite, job.ID); err != nil {
		return err
	}
	service, err := learning.NewService(store, nil)
	if err != nil {
		return err
	}
	run, _, runErr := service.RunRegression(runCtx, learning.RegressionRequest{
		SuiteName: learning.ReleaseSuite, SuiteVersion: learning.ReleaseSuiteVersion, BaselineVersion: "current",
		CandidateID: candidate.ID, CandidateVersion: candidate.Version,
		ModelConfig: map[string]string{"configuration_sha256": configuration, "job_id": job.ID},
		Baseline:    s.replay, Candidate: excerptReplay{s.replay},
		Policy: learning.GuardrailPolicy{RequireCandidatePass: true, NoCorrectnessRegression: true, CitationMustNotDrop: true, CoverageMustNotDrop: true, MaxLatencyIncreaseMS: 3000},
	})
	if ctx.Err() != nil {
		return ctx.Err()
	} // Preserve the running job for restart recovery.
	if runErr != nil {
		return finish("regression_execution_failed", run.ID)
	}
	return finish("", run.ID)
}
