package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/config"
	"go-starter/internal/database"
	"go-starter/internal/db"
	"go-starter/internal/mailer"
	"go-starter/internal/progress"
	"go-starter/internal/ws"
)

// BulkEmailService manages bulk email job creation, background delivery, and progress lookups.
type BulkEmailService struct {
	store             database.Store
	progressStore     progress.Store
	sender            mailer.Sender
	hub               *ws.Hub
	log               *slog.Logger
	workerConcurrency int
	appCtx            context.Context
	wg                sync.WaitGroup
}

// NewBulkEmailService builds a BulkEmailService tied to appCtx for clean shutdown.
func NewBulkEmailService(
	appCtx context.Context,
	store database.Store,
	progressStore progress.Store,
	sender mailer.Sender,
	hub *ws.Hub,
	log *slog.Logger,
	cfg config.EmailConfig,
) *BulkEmailService {
	concurrency := cfg.WorkerConcurrency
	if concurrency < 1 {
		concurrency = 1
	}
	if appCtx == nil {
		appCtx = context.Background()
	}
	return &BulkEmailService{
		store:             store,
		progressStore:     progressStore,
		sender:            sender,
		hub:               hub,
		log:               log,
		workerConcurrency: concurrency,
		appCtx:            appCtx,
	}
}

// CreateJob persists the job and recipient emails in PostgreSQL, initializes Redis progress,
// and starts asynchronous delivery.
func (s *BulkEmailService) CreateJob(ctx context.Context, message string, emails []string) (progress.JobProgress, error) {
	if len(emails) == 0 {
		return progress.JobProgress{}, apperror.BadRequest("at least one recipient email is required")
	}

	jobID := uuid.New()
	err := s.store.ExecTx(ctx, func(q db.Querier) error {
		if _, err := q.CreateJob(ctx, db.CreateJobParams{
			JobID:   jobID,
			Message: message,
		}); err != nil {
			return fmt.Errorf("create job: %w", err)
		}

		rows := make([]db.InsertJobEmailsParams, 0, len(emails))
		for _, email := range emails {
			rows = append(rows, db.InsertJobEmailsParams{
				JobID:  jobID,
				Email:  email,
				Status: progress.EmailStatusPending,
			})
		}
		if _, err := q.InsertJobEmails(ctx, rows); err != nil {
			return fmt.Errorf("insert job emails: %w", err)
		}
		return nil
	})
	if err != nil {
		return progress.JobProgress{}, err
	}

	jobIDStr := jobID.String()
	if err := s.progressStore.InitJob(ctx, jobIDStr, len(emails)); err != nil {
		return progress.JobProgress{}, fmt.Errorf("initialize redis job progress: %w", err)
	}

	initial := progress.JobProgress{
		JobID:           jobIDStr,
		TotalEmails:     len(emails),
		SentEmails:      0,
		SuccessEmails:   0,
		FailedEmails:    0,
		Status:          progress.StatusPending,
		ProgressPercent: 0,
	}

	if s.hub != nil {
		s.hub.Broadcast(initial)
	}

	s.wg.Add(1)
	go s.processJob(jobID, message, emails)

	return initial, nil
}

// GetJobProgress reads job progress from Redis, falling back to PostgreSQL if the cache entry is missing.
func (s *BulkEmailService) GetJobProgress(ctx context.Context, jobID uuid.UUID) (progress.JobProgress, error) {
	jobIDStr := jobID.String()
	prog, err := s.progressStore.GetProgress(ctx, jobIDStr)
	if err == nil {
		return prog, nil
	}
	if !errors.Is(err, progress.ErrNotFound) {
		if s.log != nil {
			s.log.Warn("redis progress lookup failed, falling back to postgres",
				slog.String("job_id", jobIDStr),
				slog.Any("error", err),
			)
		}
	}

	summary, dbErr := s.store.GetJobProgressSummary(ctx, jobID)
	if dbErr != nil {
		return progress.JobProgress{}, dbErr
	}

	total := int(summary.TotalEmails)
	sent := int(summary.SentEmails)
	status := progress.StatusPending
	switch {
	case total > 0 && sent >= total:
		status = progress.StatusCompleted
	case sent > 0:
		status = progress.StatusProcessing
	}

	return progress.JobProgress{
		JobID:           jobIDStr,
		TotalEmails:     total,
		SentEmails:      sent,
		SuccessEmails:   int(summary.SuccessEmails),
		FailedEmails:    int(summary.FailedEmails),
		Status:          status,
		ProgressPercent: progress.ComputePercent(sent, total),
	}, nil
}

// Wait blocks until all background bulk-email jobs finish.
func (s *BulkEmailService) Wait() {
	s.wg.Wait()
}

func (s *BulkEmailService) processJob(jobID uuid.UUID, message string, emails []string) {
	defer s.wg.Done()

	ctx := s.appCtx
	jobIDStr := jobID.String()

	jobsCh := make(chan string, len(emails))
	for _, email := range emails {
		jobsCh <- email
	}
	close(jobsCh)

	workers := min(s.workerConcurrency, len(emails))
	var workerWG sync.WaitGroup
	workerWG.Add(workers)

	for range workers {
		go func() {
			defer workerWG.Done()
			for email := range jobsCh {
				if ctx.Err() != nil {
					return
				}
				s.deliverSingle(ctx, jobID, jobIDStr, email, message)
			}
		}()
	}

	workerWG.Wait()

	if err := s.store.TouchJobUpdatedAt(ctx, jobID); err != nil && s.log != nil {
		s.log.Error("touch job updated_at failed", slog.String("job_id", jobIDStr), slog.Any("error", err))
	}
}

func (s *BulkEmailService) deliverSingle(ctx context.Context, jobID uuid.UUID, jobIDStr, email, message string) {
	status := progress.EmailStatusSuccess
	if err := s.sender.Send(ctx, email, message); err != nil {
		status = progress.EmailStatusFailed
		if s.log != nil {
			s.log.Warn("email delivery failed",
				slog.String("job_id", jobIDStr),
				slog.String("email", email),
				slog.Any("error", err),
			)
		}
	}

	if err := s.store.UpdateEmailStatus(ctx, db.UpdateEmailStatusParams{
		JobID:  jobID,
		Email:  email,
		Status: status,
	}); err != nil && s.log != nil {
		s.log.Error("update email status in postgres failed",
			slog.String("job_id", jobIDStr),
			slog.String("email", email),
			slog.Any("error", err),
		)
	}

	prog, err := s.progressStore.RecordEmailResult(ctx, jobIDStr, email, status)
	if err != nil {
		if s.log != nil {
			s.log.Error("record email result in redis failed",
				slog.String("job_id", jobIDStr),
				slog.String("email", email),
				slog.Any("error", err),
			)
		}
		return
	}

	if s.hub != nil {
		s.hub.Broadcast(prog)
	}
}
