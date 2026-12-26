package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/mediagrap/mediagrap/internal/events"
)

// State constants for durable jobs
const (
	StateQueued      = "queued"
	StateRunning     = "running"
	StateSucceeded   = "succeeded"
	StateFailed      = "failed"
	StateCancelled   = "cancelled"
	StateInterrupted = "interrupted"
)

type Job struct {
	ScanAdded       *int    `json:"scanAdded,omitempty"`
	ScanRestored    *int    `json:"scanRestored,omitempty"`
	ScanMissing     *int    `json:"scanMissing,omitempty"`
	ScanAddedIDs    []int64 `json:"-"`
	ScanRestoredIDs []int64 `json:"-"`
	ScanMissingIDs  []int64 `json:"-"`
	ID              int64   `json:"id"`
	Kind            string  `json:"kind"`
	SourceID        *int64  `json:"sourceId"`
	State           string  `json:"state"`
	ProgressCurrent int     `json:"progressCurrent"`
	ProgressTotal   int     `json:"progressTotal"`
	Message         string  `json:"message"`
	ErrorMessage    string  `json:"errorMessage"`
	Payload         string  `json:"-"`
	RetryCount      int     `json:"retryCount"`
	MaxRetries      int     `json:"maxRetries"`
	CreatedAt       string  `json:"createdAt"`
	StartedAt       string  `json:"startedAt,omitempty"`
	CompletedAt     string  `json:"completedAt,omitempty"`
	UpdatedAt       string  `json:"updatedAt"`
}

type Event struct {
	ID              int64  `json:"id"`
	JobID           int64  `json:"jobId"`
	State           string `json:"state"`
	ProgressCurrent int    `json:"progressCurrent"`
	ProgressTotal   int    `json:"progressTotal"`
	Message         string `json:"message"`
	CreatedAt       string `json:"createdAt"`
}

type HandlerFunc func(ctx context.Context, job Job, updateProgress func(current int, message string)) error

// ProgressFunc reports a running job's processed count, optional total, and
// human-readable phase. A zero total means progress is indeterminate.
type ProgressFunc func(current, total int, message string)

// ProgressHandlerFunc is HandlerFunc with total-aware progress reporting.
type ProgressHandlerFunc func(ctx context.Context, job Job, updateProgress ProgressFunc) error

type Service struct {
	outboxLimit      int
	db               *sql.DB
	logger           *slog.Logger
	handlers         map[string]ProgressHandlerFunc
	cancels          map[int64]context.CancelFunc
	mu               sync.RWMutex
	publicURL        string
	terminalObserver func(context.Context, Job)
}

func NewService(db *sql.DB, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db:          db,
		outboxLimit: 100000,
		logger:      logger,
		handlers:    make(map[string]ProgressHandlerFunc),
		cancels:     make(map[int64]context.CancelFunc),
	}
}

// SetPublicURL supplies the optional absolute application URL used in
// outbound library summary links. Empty keeps links relative to the app.
func (s *Service) SetPublicURL(value string) {
	s.mu.Lock()
	s.publicURL = value
	s.mu.Unlock()
}

// SetTerminalObserver receives a committed terminal job after its transaction
// has completed. Observers must treat file writes as already final and must not
// replay the handler.
func (s *Service) SetTerminalObserver(observer func(context.Context, Job)) {
	s.mu.Lock()
	s.terminalObserver = observer
	s.mu.Unlock()
}

// RegisterHandler keeps the legacy current/total-less progress callback for
// handlers whose total is fixed when the job is queued.
func (s *Service) RegisterHandler(kind string, handler HandlerFunc) {
	s.RegisterHandlerWithProgress(kind, func(ctx context.Context, job Job, updateProgress ProgressFunc) error {
		return handler(ctx, job, func(current int, message string) {
			updateProgress(current, job.ProgressTotal, message)
		})
	})
}

// RegisterHandlerWithProgress lets handlers maintain progress_total while the
// job runs, for example a scan that learns its final size during the walk.
func (s *Service) RegisterHandlerWithProgress(kind string, handler ProgressHandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers[kind] = handler
}

func (s *Service) Queue(ctx context.Context, kind string, sourceID *int64) (Job, error) {
	return s.QueuePayload(ctx, kind, sourceID, []byte(`{}`))
}

func (s *Service) SetOutboxLimit(limit int) {
	if limit > 0 {
		s.outboxLimit = limit
	}
}

var ErrJobNotFound = errors.New("job not found")

var ErrRenameUnavailable = errors.New("rename plan is no longer available or already queued")

var ErrScanAlreadyActive = errors.New("a scan for this source is already queued or running")

func (s *Service) QueuePayload(ctx context.Context, kind string, sourceID *int64, payload []byte) (Job, error) {
	var backlog int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM system_events WHERE dispatched_at IS NULL)+(SELECT COUNT(*) FROM webhook_deliveries WHERE state IN ('queued','retry_wait','delivering'))`).Scan(&backlog); err != nil {
		return Job{}, err
	}
	if backlog >= s.outboxLimit {
		return Job{}, errors.New("integration backlog capacity reached")
	}
	if backlog >= s.outboxLimit*8/10 {
		s.logger.Warn("integration backlog approaching capacity", "pending", backlog)
	}
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	query := `INSERT INTO jobs(kind, source_id, state, payload, max_retries) SELECT ?1, ?2, ?3, ?4, 2`
	switch kind {
	case "scan":
		query += ` WHERE NOT EXISTS(SELECT 1 FROM jobs WHERE kind='scan' AND source_id=?2 AND state IN ('queued','running'))`
	case "rename_execute":
		query += ` WHERE EXISTS(SELECT 1 FROM rename_plans WHERE id=json_extract(?4,'$.planId') AND state='previewed' AND has_conflicts=0)
			AND NOT EXISTS(SELECT 1 FROM jobs WHERE kind='rename_execute' AND state IN ('queued','running')
			AND json_extract(payload,'$.planId')=json_extract(?4,'$.planId'))`
	}
	result, err := s.db.ExecContext(ctx, query, kind, sourceID, StateQueued, string(payload))
	if err != nil {
		return Job{}, fmt.Errorf("queue job: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return Job{}, err
	}
	if changed == 0 {
		if kind == "rename_execute" {
			return Job{}, ErrRenameUnavailable
		}
		return Job{}, ErrScanAlreadyActive
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Job{}, fmt.Errorf("get job id: %w", err)
	}
	job, err := s.Get(ctx, id)
	if err == nil {
		s.recordEvent(ctx, job, "Job queued")
	}
	return job, err
}

func (s *Service) List(ctx context.Context) ([]Job, error) {
	return s.list(ctx, "ORDER BY id DESC LIMIT 100")
}

// ActiveScans uses a fixed-size keyset page, independently of recent history.
func (s *Service) ActiveScans(ctx context.Context, after int64) ([]Job, error) {
	return s.list(ctx, "WHERE kind='scan' AND state IN ('queued','running') AND id>? ORDER BY id LIMIT 100", after)
}

const jobColumns = `id, kind, source_id, state, progress_current, progress_total, message, error_message, payload, retry_count, max_retries, created_at, COALESCE(started_at,''), COALESCE(completed_at,''), updated_at,scan_added,scan_restored,scan_missing,scan_added_ids,scan_restored_ids,scan_missing_ids`

func scanJob(row interface{ Scan(...any) error }) (Job, error) {
	var job Job
	var added, restored, missing string
	err := row.Scan(&job.ID, &job.Kind, &job.SourceID, &job.State, &job.ProgressCurrent, &job.ProgressTotal, &job.Message, &job.ErrorMessage, &job.Payload, &job.RetryCount, &job.MaxRetries, &job.CreatedAt, &job.StartedAt, &job.CompletedAt, &job.UpdatedAt, &job.ScanAdded, &job.ScanRestored, &job.ScanMissing, &added, &restored, &missing)
	if err == nil {
		if added != "" && added != "[]" {
			_ = json.Unmarshal([]byte(added), &job.ScanAddedIDs)
		}
		if restored != "" && restored != "[]" {
			_ = json.Unmarshal([]byte(restored), &job.ScanRestoredIDs)
		}
		if missing != "" && missing != "[]" {
			_ = json.Unmarshal([]byte(missing), &job.ScanMissingIDs)
		}
	}
	return job, err
}

func (s *Service) list(ctx context.Context, suffix string, args ...any) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+jobColumns+` FROM jobs `+suffix, args...)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	defer rows.Close()

	items := make([]Job, 0)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, fmt.Errorf("scan job: %w", err)
		}
		items = append(items, job)
	}
	return items, rows.Err()
}

func (s *Service) Get(ctx context.Context, id int64) (Job, error) {
	job, err := scanJob(s.db.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrJobNotFound
	}
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

func (s *Service) Cancel(ctx context.Context, id int64) (Job, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	job, err := scanJob(tx.QueryRowContext(ctx, `UPDATE jobs SET state='cancelled', message='Cancellation requested', error_message='', completed_at=datetime('now'), updated_at=datetime('now') WHERE id=? AND state IN ('queued','running') RETURNING `+jobColumns, id))
	if errors.Is(err, sql.ErrNoRows) {
		if err = tx.QueryRowContext(ctx, "SELECT id FROM jobs WHERE id=?", id).Scan(&id); errors.Is(err, sql.ErrNoRows) {
			return Job{}, ErrJobNotFound
		} else if err != nil {
			return Job{}, err
		}
		return Job{}, errors.New("only queued or running jobs can be cancelled")
	}
	if err != nil {
		return Job{}, fmt.Errorf("cancel job: %w", err)
	}
	if job.Kind == "rename_execute" {
		if err = cancelUnpublishedRename(ctx, tx, job); err != nil {
			return Job{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO job_events(job_id,state,progress_current,progress_total,message) VALUES(?,?,?,?,?)`, job.ID, job.State, job.ProgressCurrent, job.ProgressTotal, job.Message); err != nil {
		return Job{}, err
	}
	if err = tx.Commit(); err != nil {
		return Job{}, err
	}
	s.mu.RLock()
	cancel := s.cancels[id]
	s.mu.RUnlock()
	if cancel != nil {
		cancel()
	} else {
		// Queued jobs have no handler that could publish a file after this
		// transaction. Running jobs notify again when their cancelled handler
		// returns so a publication racing with cancellation is observed.
		s.notifyTerminalObserver(ctx, id)
	}
	s.logger.Info("job cancellation requested", "job_id", id, "kind", job.Kind)
	return job, nil
}

// The previewed -> needs_review intent is the publication boundary. A
// cancellation before it owns the untouched plan, even during preflight.
// After that boundary the handler records the actual per-file results.
func cancelUnpublishedRename(ctx context.Context, tx *sql.Tx, job Job) error {
	var planID string
	err := tx.QueryRowContext(ctx, `UPDATE rename_plans SET state='cancelled',updated_at=CURRENT_TIMESTAMP,
		items_json=(SELECT json_group_array(json_set(value,'$.status',
			CASE WHEN value->>'status'='pending' THEN 'skipped' ELSE value->>'status' END))
			FROM json_each(rename_plans.items_json))
		WHERE id=json_extract(?,'$.planId') AND state='previewed' RETURNING id`, job.Payload).Scan(&planID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_entries(action,media_item_id,show_id,detail,outcome,recoverability)
		SELECT 'rename_apply',media_item_id,tv_show_id,?,'cancelled','none' FROM rename_plans WHERE id=?`,
		fmt.Sprintf("Plan %s, job %d cancelled before publication", planID, job.ID), planID)
	return err
}

func (s *Service) Retry(ctx context.Context, id int64) (Job, error) {
	job, err := s.Get(ctx, id)
	if err != nil {
		return Job{}, err
	}
	if job.Kind == "automation_apply" || job.Kind == "automation_task" || job.Kind == "tv_season_scrape" || job.Kind == "rename_execute" {
		return Job{}, errors.New("this job requires its scoped retry or a new approved plan")
	}
	if job.State != StateFailed && job.State != StateCancelled && job.State != StateInterrupted {
		return Job{}, errors.New("only failed, cancelled, or interrupted jobs can be retried")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE jobs SET state='queued', progress_current=0, progress_total=CASE WHEN kind='scan' THEN 0 ELSE progress_total END, scan_added=NULL,scan_restored=NULL,scan_missing=NULL,scan_added_ids='[]',scan_restored_ids='[]',scan_missing_ids='[]',message='Retry queued', error_message='', started_at=NULL, completed_at=NULL, next_run_at=NULL, retry_count=retry_count+1, updated_at=datetime('now') WHERE id=? AND state IN ('failed','cancelled','interrupted') AND (kind!='scan' OR NOT EXISTS(SELECT 1 FROM jobs active WHERE active.kind='scan' AND active.source_id=jobs.source_id AND active.state IN ('queued','running')))`, id)
	if err != nil {
		return Job{}, fmt.Errorf("retry job: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil {
		return Job{}, err
	} else if n == 0 {
		return Job{}, errors.New("job state changed or another scan is active")
	}
	job, err = s.Get(ctx, id)
	if err == nil {
		s.recordEvent(ctx, job, job.Message)
		s.logger.Info("job retry queued", "job_id", id, "kind", job.Kind, "retry_count", job.RetryCount)
	}
	return job, err
}

// LatestEventID returns the highest persisted job event ID, or 0 when none
// exist. New SSE subscribers use it to avoid replaying historical events.
func (s *Service) LatestEventID(ctx context.Context) (int64, error) {
	var id int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM job_events`).Scan(&id); err != nil {
		return 0, fmt.Errorf("latest job event id: %w", err)
	}
	return id, nil
}

func (s *Service) EventsAfter(ctx context.Context, cursor int64, limit int) ([]Event, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, job_id, state, progress_current, progress_total, message, created_at FROM job_events WHERE id>? ORDER BY id LIMIT ?`, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("list job events: %w", err)
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.ID, &event.JobID, &event.State, &event.ProgressCurrent, &event.ProgressTotal, &event.Message, &event.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *Service) recordEvent(ctx context.Context, job Job, message string) {
	_, _ = s.db.ExecContext(ctx, `INSERT INTO job_events(job_id,state,progress_current,progress_total,message) VALUES(?,?,?,?,?)`, job.ID, job.State, job.ProgressCurrent, job.ProgressTotal, message)
}

func (s *Service) RunWorker(ctx context.Context) {
	// A process restart cannot safely resume a handler halfway through a file
	// rename. Mark abandoned work explicitly; queued jobs remain idempotent and
	// can be retried by the operator or a later recovery policy.
	for {
		rows, err := s.db.QueryContext(ctx, `UPDATE jobs SET state='interrupted', updated_at=datetime('now'), completed_at=datetime('now'), error_message='worker stopped before completion' WHERE state='running' RETURNING id`)
		if err == nil {
			var interrupted []int64
			for rows.Next() {
				var id int64
				if scanErr := rows.Scan(&id); scanErr != nil {
					_ = rows.Close()
					err = scanErr
					break
				}
				interrupted = append(interrupted, id)
			}
			if rowsErr := rows.Err(); err == nil {
				err = rowsErr
			}
			if closeErr := rows.Close(); err == nil {
				err = closeErr
			}
			if err == nil {
				for _, id := range interrupted {
					s.notifyTerminalObserver(ctx, id)
				}
			}
		}
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return
		}
		s.logger.Error("job startup recovery failed; retrying in 5 seconds", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runOne(ctx)
		}
	}
}

func (s *Service) runOne(ctx context.Context) {
	var id int64
	var kind string
	err := s.db.QueryRowContext(ctx, `SELECT id, kind FROM jobs WHERE state='queued' AND (next_run_at IS NULL OR next_run_at <= datetime('now')) ORDER BY id LIMIT 1`).Scan(&id, &kind)
	if err != nil {
		return
	}

	result, err := s.db.ExecContext(ctx, `UPDATE jobs SET state='running', started_at=datetime('now'), updated_at=datetime('now'), message='Job started' WHERE id=? AND state='queued'`, id)
	if err != nil {
		return
	}
	changed, _ := result.RowsAffected()
	if changed == 0 {
		return
	}
	jobCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancels[id] = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.cancels, id)
		s.mu.Unlock()
	}()

	s.mu.RLock()
	handler, exists := s.handlers[kind]
	s.mu.RUnlock()

	job, err := s.Get(ctx, id)
	if err != nil {
		return
	}
	if job.State != StateRunning {
		return
	}

	if !exists {
		s.finish(ctx, id, StateFailed, "no handler registered for job kind")
		return
	}

	s.logger.Info("job started", "job_id", id, "kind", kind)
	s.recordEvent(ctx, job, job.Message)
	progressFn := func(current, total int, message string) {
		if current < 0 {
			current = 0
		}
		if total < 0 {
			total = 0
		}
		result, updateErr := s.db.ExecContext(ctx, `UPDATE jobs SET progress_current=?, progress_total=?, message=?, updated_at=datetime('now') WHERE id=? AND state='running'`, current, total, message, id)
		if updateErr != nil {
			return
		}
		if changed, _ := result.RowsAffected(); changed > 0 {
			if currentJob, getErr := s.Get(ctx, id); getErr == nil {
				s.recordEvent(ctx, currentJob, message)
			}
		}
	}

	if execErr := handler(jobCtx, job, progressFn); execErr != nil {
		if kind == "artwork_download" && job.RetryCount < job.MaxRetries && !errors.Is(execErr, context.Canceled) {
			if err := s.scheduleRetry(ctx, id, execErr.Error()); err == nil || errors.Is(err, sql.ErrNoRows) {
				return
			} else {
				s.logger.Error("job retry scheduling failed", "job_id", id, "kind", kind, "error", err)
			}
		}
		state := StateFailed
		if errors.Is(execErr, context.Canceled) {
			state = StateCancelled
		}
		s.finish(ctx, id, state, execErr.Error())
		return
	}
	s.finish(ctx, id, StateSucceeded, "")
}

func (s *Service) scheduleRetry(ctx context.Context, id int64, detail string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	err = tx.QueryRowContext(ctx, `UPDATE jobs SET state='queued', retry_count=retry_count+1, error_message=?, next_run_at=datetime('now', '+5 seconds'), updated_at=datetime('now') WHERE id=? AND state='running' RETURNING retry_count`, detail, id).Scan(&count)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO job_events(job_id,state,progress_current,progress_total,message) SELECT id,state,progress_current,progress_total,'Automatic retry scheduled' FROM jobs WHERE id=?`, id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.logger.Warn("job retry scheduled", "job_id", id, "kind", "artwork_download", "retry_count", count)
	return nil
}

// A failed outbox/SSE insert rolls back the terminal state. Never replay the
// handler to recover a database failure: it may already have changed files.
func (s *Service) finish(ctx context.Context, id int64, state, detail string) {
	if err := s.commitTerminal(ctx, id, state, detail); err != nil {
		s.logger.Error("job terminal commit failed; recovery required", "job_id", id)
	}
}

func (s *Service) commitTerminal(ctx context.Context, id int64, state, detail string) error {
	s.mu.RLock()
	publicURL := s.publicURL
	s.mu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE jobs SET state=?, error_message=?, message=?, completed_at=datetime('now'), updated_at=datetime('now') WHERE id=? AND state='running'`, state, detail, "Job "+state, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		_ = tx.Rollback()
		var currentState string
		if stateErr := s.db.QueryRowContext(ctx, `SELECT state FROM jobs WHERE id=?`, id).Scan(&currentState); stateErr == nil && (currentState == StateCancelled || currentState == StateInterrupted) {
			s.notifyTerminalObserver(ctx, id)
		}
		return nil
	}
	if state == StateSucceeded || state == StateFailed {
		if err = events.JobCompleted(ctx, tx, id, publicURL); err != nil {
			var summaryErr *events.SummaryError
			if errors.As(err, &summaryErr) {
				s.logger.Warn("library summary event skipped", "job_id", id, "error", summaryErr)
			} else {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO job_events(job_id,state,progress_current,progress_total,message) SELECT id,state,progress_current,progress_total,message FROM jobs WHERE id=?`, id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.logger.Info("job terminal state committed", "job_id", id, "state", state)
	s.notifyTerminalObserver(ctx, id)
	return nil
}

func (s *Service) notifyTerminalObserver(ctx context.Context, id int64) {
	s.mu.RLock()
	observer := s.terminalObserver
	s.mu.RUnlock()
	if observer == nil {
		return
	}
	observerContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	job, err := s.Get(observerContext, id)
	if err != nil {
		s.logger.Warn("terminal observer could not load job", "job_id", id, "error", err)
		return
	}
	observer(observerContext, job)
}
