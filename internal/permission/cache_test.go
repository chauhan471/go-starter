package permission

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemoryCache_HitExpiryAndInvalidation(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cache := NewMemoryCache(30 * time.Second)
	cache.nowFn = func() time.Time { return now }

	tenantA := uuid.New()
	tenantB := uuid.New()
	user1 := uuid.New()
	user2 := uuid.New()

	var calls atomic.Int32
	loader := func(_ context.Context, tid, uid uuid.UUID) ([]string, error) {
		calls.Add(1)
		if tid == tenantA && uid == user1 {
			return []string{"user:read", "user:create"}, nil
		}
		return []string{"user:read"}, nil
	}

	// First call misses cache and calls loader once
	ok, err := cache.HasPermission(context.Background(), tenantA, user1, "user:create", loader)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, int32(1), calls.Load())

	// Second call hits cache
	ok, err = cache.HasPermission(context.Background(), tenantA, user1, "user:delete", loader)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, int32(1), calls.Load())

	// Load tenantA/user2 and tenantB/user1
	_, err = cache.HasPermission(context.Background(), tenantA, user2, "user:read", loader)
	require.NoError(t, err)
	_, err = cache.HasPermission(context.Background(), tenantB, user1, "user:read", loader)
	require.NoError(t, err)
	assert.Equal(t, int32(3), calls.Load())

	// InvalidateUser only invalidates (tenantA, user1)
	cache.InvalidateUser(tenantA, user1)
	_, err = cache.HasPermission(context.Background(), tenantA, user2, "user:read", loader)
	require.NoError(t, err)
	assert.Equal(t, int32(3), calls.Load())

	_, err = cache.HasPermission(context.Background(), tenantA, user1, "user:read", loader)
	require.NoError(t, err)
	assert.Equal(t, int32(4), calls.Load())

	// InvalidateTenant invalidates all users in tenantA, leaving tenantB cached
	cache.InvalidateTenant(tenantA)
	_, err = cache.HasPermission(context.Background(), tenantB, user1, "user:read", loader)
	require.NoError(t, err)
	assert.Equal(t, int32(4), calls.Load())

	_, err = cache.HasPermission(context.Background(), tenantA, user1, "user:read", loader)
	require.NoError(t, err)
	_, err = cache.HasPermission(context.Background(), tenantA, user2, "user:read", loader)
	require.NoError(t, err)
	assert.Equal(t, int32(6), calls.Load())

	// TTL expiry forces reload
	now = now.Add(31 * time.Second)
	_, err = cache.HasPermission(context.Background(), tenantA, user1, "user:read", loader)
	require.NoError(t, err)
	assert.Equal(t, int32(7), calls.Load())
}

func TestMemoryCache_SingleflightCoalescesConcurrentRequests(t *testing.T) {
	cache := NewMemoryCache(time.Minute)
	tenantID := uuid.New()
	userID := uuid.New()

	var calls atomic.Int32
	loader := func(_ context.Context, _, _ uuid.UUID) ([]string, error) {
		calls.Add(1)
		time.Sleep(20 * time.Millisecond)
		return []string{"role:read"}, nil
	}

	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := cache.HasPermission(context.Background(), tenantID, userID, "role:read", loader)
			assert.NoError(t, err)
			assert.True(t, ok)
		}()
	}
	wg.Wait()

	assert.Equal(t, int32(1), calls.Load())
}
