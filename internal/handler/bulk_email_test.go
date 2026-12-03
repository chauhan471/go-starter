package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/config"
	"go-starter/internal/database"
	"go-starter/internal/db"
	"go-starter/internal/handler"
	"go-starter/internal/mailer"
	"go-starter/internal/progress"
	"go-starter/internal/server"
	"go-starter/internal/service"
	"go-starter/internal/ws"
)

type memDBStore struct {
	mu     sync.RWMutex
	jobs   map[uuid.UUID]db.Job
	emails map[uuid.UUID][]db.Email
}

func newMemDBStore() *memDBStore {
	return &memDBStore{
		jobs:   make(map[uuid.UUID]db.Job),
		emails: make(map[uuid.UUID][]db.Email),
	}
}

func (m *memDBStore) Ping(context.Context) (int32, error)     { return 1, nil }
func (m *memDBStore) HealthCheck(context.Context) error       { return nil }
func (m *memDBStore) ExecTx(_ context.Context, fn func(db.Querier) error) error {
	return fn(m)
}

func (m *memDBStore) CreateJob(_ context.Context, arg db.CreateJobParams) (db.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	job := db.Job{
		JobID:      arg.JobID,
		Message:    arg.Message,
		InsertedAt: now,
		UpdatedAt:  now,
	}
	m.jobs[arg.JobID] = job
	return job, nil
}

func (m *memDBStore) GetJob(_ context.Context, jobID uuid.UUID) (db.Job, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	job, ok := m.jobs[jobID]
	if !ok {
		return db.Job{}, pgx.ErrNoRows
	}
	return job, nil
}

func (m *memDBStore) TouchJobUpdatedAt(_ context.Context, jobID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if job, ok := m.jobs[jobID]; ok {
		job.UpdatedAt = time.Now()
		m.jobs[jobID] = job
	}
	return nil
}

func (m *memDBStore) InsertJobEmails(_ context.Context, arg []db.InsertJobEmailsParams) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for _, row := range arg {
		m.emails[row.JobID] = append(m.emails[row.JobID], db.Email{
			JobID:      row.JobID,
			Email:      row.Email,
			Status:     row.Status,
			InsertedAt: now,
			UpdatedAt:  now,
		})
	}
	return int64(len(arg)), nil
}

func (m *memDBStore) UpdateEmailStatus(_ context.Context, arg db.UpdateEmailStatusParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.emails[arg.JobID]
	for i := range list {
		if list[i].Email == arg.Email {
			list[i].Status = arg.Status
			list[i].UpdatedAt = time.Now()
		}
	}
	return nil
}

func (m *memDBStore) ListEmailsByJob(_ context.Context, jobID uuid.UUID) ([]db.Email, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]db.Email, len(m.emails[jobID]))
	copy(out, m.emails[jobID])
	return out, nil
}

func (m *memDBStore) GetJobProgressSummary(_ context.Context, jobID uuid.UUID) (db.GetJobProgressSummaryRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	job, ok := m.jobs[jobID]
	if !ok {
		return db.GetJobProgressSummaryRow{}, pgx.ErrNoRows
	}

	var sent, success, failed int32
	list := m.emails[jobID]
	for _, e := range list {
		switch e.Status {
		case progress.EmailStatusSuccess:
			sent++
			success++
		case progress.EmailStatusFailed:
			sent++
			failed++
		}
	}

	return db.GetJobProgressSummaryRow{
		JobID:         job.JobID,
		Message:       job.Message,
		InsertedAt:    job.InsertedAt,
		UpdatedAt:     job.UpdatedAt,
		TotalEmails:   int32(len(list)),
		SentEmails:    sent,
		SuccessEmails: success,
		FailedEmails:  failed,
	}, nil
}

var _ database.Store = (*memDBStore)(nil)

func setupBulkEmailTestServer(t *testing.T, delay time.Duration) (*httptest.Server, *miniredis.Miniredis, *progress.RedisStore, *service.BulkEmailService) {
	t.Helper()

	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })

	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	memDB := newMemDBStore()
	progStore := progress.NewRedisStore(redisClient, time.Hour)
	hub := ws.NewHub(discardLog)
	sender := mailer.NewSimulatedSender(delay, discardLog)
	svc := service.NewBulkEmailService(context.Background(), memDB, progStore, sender, hub, discardLog, config.EmailConfig{
		SendDelay:         delay,
		WorkerConcurrency: 2,
		ProgressTTL:       time.Hour,
	})
	bulkHandler := handler.NewBulkEmailHandler(svc, hub)

	cfg := config.Config{
		App:  config.AppConfig{Name: "test", Env: "test", Port: "8080"},
		CORS: config.CORSConfig{AllowedOrigins: "*"},
	}

	engine := server.NewRouter(cfg, discardLog, server.Dependencies{
		Store:         memDB,
		ProgressStore: progStore,
		BulkEmail:     bulkHandler,
	})

	ts := httptest.NewServer(engine)
	t.Cleanup(func() {
		svc.Wait()
		ts.Close()
	})
	return ts, mr, progStore, svc
}

func buildBulkMultipart(t *testing.T, message, csvContent string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if message != "" {
		require.NoError(t, mw.WriteField("message", message))
	}
	if csvContent != "" {
		fw, err := mw.CreateFormFile("file", "emails.csv")
		require.NoError(t, err)
		_, err = io.WriteString(fw, csvContent)
		require.NoError(t, err)
	}
	require.NoError(t, mw.Close())
	return &buf, mw.FormDataContentType()
}

func TestBulkEmails_EndToEndAndWebSocket(t *testing.T) {
	ts, mr, progStore, svc := setupBulkEmailTestServer(t, 25*time.Millisecond)

	body, contentType := buildBulkMultipart(t, "Hello team!", "email\nabc@abc.com\nxyz@abc.com\nbad@fail.test\n")
	resp, err := http.Post(ts.URL+"/send-bulk-emails", contentType, body)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusAccepted, resp.StatusCode)

	var submitEnv struct {
		Data progress.JobProgress `json:"data"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&submitEnv))
	jobID := submitEnv.Data.JobID
	require.NotEmpty(t, jobID)
	assert.Equal(t, 3, submitEnv.Data.TotalEmails)

	// Connect WebSocket client to track live job progress updates.
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/jobs/" + jobID
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	var finalWS progress.JobProgress
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, msgBytes, err := conn.ReadMessage()
		require.NoError(t, err)

		var update progress.JobProgress
		require.NoError(t, json.Unmarshal(msgBytes, &update))
		finalWS = update
		if update.Status == progress.StatusCompleted {
			break
		}
	}

	svc.Wait()
	assert.Equal(t, progress.StatusCompleted, finalWS.Status)
	assert.Equal(t, 3, finalWS.TotalEmails)
	assert.Equal(t, 3, finalWS.SentEmails)
	assert.Equal(t, 2, finalWS.SuccessEmails)
	assert.Equal(t, 1, finalWS.FailedEmails)
	assert.Equal(t, 100.0, finalWS.ProgressPercent)

	// Verify GET /jobs/{job_id} returns completed progress from Redis.
	getResp, err := http.Get(ts.URL + "/jobs/" + jobID)
	require.NoError(t, err)
	defer func() { _ = getResp.Body.Close() }()
	assert.Equal(t, http.StatusOK, getResp.StatusCode)

	var jobEnv struct {
		Data progress.JobProgress `json:"data"`
	}
	require.NoError(t, json.NewDecoder(getResp.Body).Decode(&jobEnv))
	assert.Equal(t, 3, jobEnv.Data.SentEmails)
	assert.Equal(t, 2, jobEnv.Data.SuccessEmails)
	assert.Equal(t, 1, jobEnv.Data.FailedEmails)

	// Verify per-email Redis keys: job/{job_id}/{email} -> success/failed.
	s1, err := progStore.GetEmailStatus(context.Background(), jobID, "abc@abc.com")
	require.NoError(t, err)
	assert.Equal(t, progress.EmailStatusSuccess, s1)

	s3, err := progStore.GetEmailStatus(context.Background(), jobID, "bad@fail.test")
	require.NoError(t, err)
	assert.Equal(t, progress.EmailStatusFailed, s3)

	// Verify Postgres fallback when Redis is flushed.
	mr.FlushAll()
	fallbackResp, err := http.Get(ts.URL + "/jobs/" + jobID)
	require.NoError(t, err)
	defer func() { _ = fallbackResp.Body.Close() }()
	assert.Equal(t, http.StatusOK, fallbackResp.StatusCode)

	var fbEnv struct {
		Data progress.JobProgress `json:"data"`
	}
	require.NoError(t, json.NewDecoder(fallbackResp.Body).Decode(&fbEnv))
	assert.Equal(t, progress.StatusCompleted, fbEnv.Data.Status)
	assert.Equal(t, 3, fbEnv.Data.SentEmails)
}

func TestBulkEmails_ValidationAndNotFound(t *testing.T) {
	ts, _, _, _ := setupBulkEmailTestServer(t, 0)

	t.Run("rejects missing message", func(t *testing.T) {
		body, ct := buildBulkMultipart(t, "", "abc@abc.com\n")
		resp, err := http.Post(ts.URL+"/send-bulk-emails", ct, body)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("rejects missing csv file", func(t *testing.T) {
		body, ct := buildBulkMultipart(t, "hello", "")
		resp, err := http.Post(ts.URL+"/send-bulk-emails", ct, body)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("rejects invalid job_id format", func(t *testing.T) {
		resp, err := http.Get(ts.URL + "/jobs/not-a-uuid")
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("returns 404 for unknown job_id", func(t *testing.T) {
		resp, err := http.Get(ts.URL + "/jobs/" + uuid.NewString())
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})
}
