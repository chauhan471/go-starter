package progress

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"go-starter/internal/config"
)

const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusCompleted  = "completed"

	EmailStatusPending = "pending"
	EmailStatusSuccess = "success"
	EmailStatusFailed  = "failed"
)

// ErrNotFound is returned when a job progress key does not exist in Redis.
var ErrNotFound = errors.New("job progress not found")

// JobProgress represents the real-time progress snapshot of a bulk email job.
type JobProgress struct {
	JobID           string  `json:"job_id"`
	TotalEmails     int     `json:"total_emails"`
	SentEmails      int     `json:"sent_emails"`
	SuccessEmails   int     `json:"success_emails"`
	FailedEmails    int     `json:"failed_emails"`
	Status          string  `json:"status"`
	ProgressPercent float64 `json:"progress_percent"`
	LastEmail       string  `json:"last_email,omitempty"`
	LastStatus      string  `json:"last_status,omitempty"`
}

// ComputePercent calculates rounded completion percentage [0, 100].
func ComputePercent(sent, total int) float64 {
	if total <= 0 {
		return 0
	}
	pct := (float64(sent) / float64(total)) * 100
	if pct > 100 {
		pct = 100
	}
	return math.Round(pct*100) / 100
}

// Store defines Redis operations for tracking bulk email job progress.
type Store interface {
	Ping(ctx context.Context) error
	InitJob(ctx context.Context, jobID string, totalEmails int) error
	RecordEmailResult(ctx context.Context, jobID, email, status string) (JobProgress, error)
	GetProgress(ctx context.Context, jobID string) (JobProgress, error)
	GetEmailStatus(ctx context.Context, jobID, email string) (string, error)
}

// RedisStore stores job progress and per-email statuses in Redis.
type RedisStore struct {
	client *redis.Client
	ttl    time.Duration
}

// NewRedisClient creates and verifies a Redis client from RedisConfig.
func NewRedisClient(ctx context.Context, cfg config.RedisConfig) (*redis.Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr(),
		Password: cfg.Password,
		DB:       cfg.DB,
	})

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}

	return client, nil
}

// NewRedisStore creates a RedisStore using client and key TTL.
func NewRedisStore(client *redis.Client, ttl time.Duration) *RedisStore {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &RedisStore{
		client: client,
		ttl:    ttl,
	}
}

func JobKey(jobID string) string {
	return "job/" + jobID
}

func EmailKey(jobID, email string) string {
	return "job/" + jobID + "/" + email
}

// Ping verifies Redis connectivity.
func (r *RedisStore) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

// InitJob initializes the job progress hash in Redis with sent_emails=0.
func (r *RedisStore) InitJob(ctx context.Context, jobID string, totalEmails int) error {
	key := JobKey(jobID)
	pipe := r.client.TxPipeline()
	pipe.HSet(ctx, key, map[string]any{
		"job_id":         jobID,
		"total_emails":   totalEmails,
		"sent_emails":    0,
		"success_emails": 0,
		"failed_emails":  0,
		"status":         StatusPending,
	})
	pipe.Expire(ctx, key, r.ttl)
	_, err := pipe.Exec(ctx)
	return err
}

var recordEmailScript = redis.NewScript(`
local jobKey = KEYS[1]
local emailKey = KEYS[2]
local status = ARGV[1]
local ttl = tonumber(ARGV[2])

redis.call('SET', emailKey, status, 'EX', ttl)
local sent = redis.call('HINCRBY', jobKey, 'sent_emails', 1)
if status == 'success' then
	redis.call('HINCRBY', jobKey, 'success_emails', 1)
else
	redis.call('HINCRBY', jobKey, 'failed_emails', 1)
end

local total = tonumber(redis.call('HGET', jobKey, 'total_emails') or '0')
local jobStatus = 'processing'
if sent >= total then
	jobStatus = 'completed'
end
redis.call('HSET', jobKey, 'status', jobStatus)
redis.call('EXPIRE', jobKey, ttl)

local success = tonumber(redis.call('HGET', jobKey, 'success_emails') or '0')
local failed = tonumber(redis.call('HGET', jobKey, 'failed_emails') or '0')
return {total, sent, success, failed, jobStatus}
`)

// RecordEmailResult atomically records job/{job_id}/{email} -> status and increments job progress counters.
func (r *RedisStore) RecordEmailResult(ctx context.Context, jobID, email, status string) (JobProgress, error) {
	ttlSeconds := int64(r.ttl.Seconds())
	if ttlSeconds < 1 {
		ttlSeconds = 86400
	}

	res, err := recordEmailScript.Run(ctx, r.client, []string{JobKey(jobID), EmailKey(jobID, email)}, status, ttlSeconds).Result()
	if err != nil {
		return JobProgress{}, fmt.Errorf("record email progress in redis: %w", err)
	}

	vals, ok := res.([]any)
	if !ok || len(vals) != 5 {
		return JobProgress{}, fmt.Errorf("unexpected redis script result: %T", res)
	}

	total := int(toInt64(vals[0]))
	sent := int(toInt64(vals[1]))
	success := int(toInt64(vals[2]))
	failed := int(toInt64(vals[3]))
	jobStatus, _ := vals[4].(string)

	return JobProgress{
		JobID:           jobID,
		TotalEmails:     total,
		SentEmails:      sent,
		SuccessEmails:   success,
		FailedEmails:    failed,
		Status:          jobStatus,
		ProgressPercent: ComputePercent(sent, total),
		LastEmail:       email,
		LastStatus:      status,
	}, nil
}

// GetProgress fetches the current progress snapshot for jobID from Redis.
func (r *RedisStore) GetProgress(ctx context.Context, jobID string) (JobProgress, error) {
	fields, err := r.client.HGetAll(ctx, JobKey(jobID)).Result()
	if err != nil {
		return JobProgress{}, fmt.Errorf("fetch job progress from redis: %w", err)
	}
	if len(fields) == 0 {
		return JobProgress{}, ErrNotFound
	}

	total, _ := strconv.Atoi(fields["total_emails"])
	sent, _ := strconv.Atoi(fields["sent_emails"])
	success, _ := strconv.Atoi(fields["success_emails"])
	failed, _ := strconv.Atoi(fields["failed_emails"])
	status := fields["status"]
	if status == "" {
		status = StatusPending
	}

	return JobProgress{
		JobID:           jobID,
		TotalEmails:     total,
		SentEmails:      sent,
		SuccessEmails:   success,
		FailedEmails:    failed,
		Status:          status,
		ProgressPercent: ComputePercent(sent, total),
	}, nil
}

// GetEmailStatus fetches the per-email status stored under job/{job_id}/{email}.
func (r *RedisStore) GetEmailStatus(ctx context.Context, jobID, email string) (string, error) {
	val, err := r.client.Get(ctx, EmailKey(jobID, email)).Result()
	if errors.Is(err, redis.Nil) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return val, nil
}

func toInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}

var _ Store = (*RedisStore)(nil)
