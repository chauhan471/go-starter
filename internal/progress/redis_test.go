package progress_test

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/progress"
)

func TestRedisStore_Lifecycle(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	store := progress.NewRedisStore(client, time.Hour)
	ctx := context.Background()
	jobID := "11111111-1111-1111-1111-111111111111"

	require.NoError(t, store.Ping(ctx))

	_, err := store.GetProgress(ctx, jobID)
	require.ErrorIs(t, err, progress.ErrNotFound)

	require.NoError(t, store.InitJob(ctx, jobID, 2))

	p0, err := store.GetProgress(ctx, jobID)
	require.NoError(t, err)
	assert.Equal(t, 2, p0.TotalEmails)
	assert.Equal(t, 0, p0.SentEmails)
	assert.Equal(t, progress.StatusPending, p0.Status)
	assert.Equal(t, 0.0, p0.ProgressPercent)

	p1, err := store.RecordEmailResult(ctx, jobID, "abc@abc.com", progress.EmailStatusSuccess)
	require.NoError(t, err)
	assert.Equal(t, 1, p1.SentEmails)
	assert.Equal(t, 1, p1.SuccessEmails)
	assert.Equal(t, 0, p1.FailedEmails)
	assert.Equal(t, progress.StatusProcessing, p1.Status)
	assert.Equal(t, 50.0, p1.ProgressPercent)

	p2, err := store.RecordEmailResult(ctx, jobID, "bad@fail.test", progress.EmailStatusFailed)
	require.NoError(t, err)
	assert.Equal(t, 2, p2.SentEmails)
	assert.Equal(t, 1, p2.SuccessEmails)
	assert.Equal(t, 1, p2.FailedEmails)
	assert.Equal(t, progress.StatusCompleted, p2.Status)
	assert.Equal(t, 100.0, p2.ProgressPercent)

	s1, err := store.GetEmailStatus(ctx, jobID, "abc@abc.com")
	require.NoError(t, err)
	assert.Equal(t, progress.EmailStatusSuccess, s1)

	s2, err := store.GetEmailStatus(ctx, jobID, "bad@fail.test")
	require.NoError(t, err)
	assert.Equal(t, progress.EmailStatusFailed, s2)
}
