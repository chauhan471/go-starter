package permission

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
)

// Loader fetches a user's effective permission codes within a single tenant.
type Loader func(ctx context.Context, tenantID, userID uuid.UUID) ([]string, error)

// Cache stores and resolves tenant-scoped user permission sets with TTL and stampede protection.
type Cache interface {
	HasPermission(ctx context.Context, tenantID, userID uuid.UUID, perm string, loader Loader) (bool, error)
	GetPermissions(ctx context.Context, tenantID, userID uuid.UUID, loader Loader) (map[string]struct{}, error)
	InvalidateUser(tenantID, userID uuid.UUID)
	InvalidateTenant(tenantID uuid.UUID)
}

type permCacheKey struct {
	tenantID uuid.UUID
	userID   uuid.UUID
}

type permCacheEntry struct {
	perms     map[string]struct{}
	version   uint64
	expiresAt time.Time
}

// MemoryCache is a thread-safe in-memory permission cache backed by singleflight.
type MemoryCache struct {
	ttl           time.Duration
	mu            sync.RWMutex
	entries       map[permCacheKey]permCacheEntry
	tenantVersion map[uuid.UUID]uint64
	sf            singleflight.Group
	nowFn         func() time.Time
}

// NewMemoryCache creates an in-memory permission cache with the given TTL.
// A zero or negative TTL disables caching and always delegates to loader.
func NewMemoryCache(ttl time.Duration) *MemoryCache {
	return &MemoryCache{
		ttl:           ttl,
		entries:       make(map[permCacheKey]permCacheEntry),
		tenantVersion: make(map[uuid.UUID]uint64),
		nowFn:         time.Now,
	}
}

// HasPermission reports whether (tenantID, userID) holds the specified resource:action permission.
func (c *MemoryCache) HasPermission(ctx context.Context, tenantID, userID uuid.UUID, perm string, loader Loader) (bool, error) {
	perms, err := c.GetPermissions(ctx, tenantID, userID, loader)
	if err != nil {
		return false, err
	}
	_, ok := perms[perm]
	return ok, nil
}

// GetPermissions returns the cached or freshly loaded permission set for (tenantID, userID).
func (c *MemoryCache) GetPermissions(ctx context.Context, tenantID, userID uuid.UUID, loader Loader) (map[string]struct{}, error) {
	if c.ttl <= 0 {
		list, err := loader(ctx, tenantID, userID)
		if err != nil {
			return nil, err
		}
		return sliceToSet(list), nil
	}

	key := permCacheKey{tenantID: tenantID, userID: userID}
	now := c.nowFn()

	c.mu.RLock()
	ver := c.tenantVersion[tenantID]
	if entry, ok := c.entries[key]; ok && entry.version == ver && now.Before(entry.expiresAt) {
		c.mu.RUnlock()
		return entry.perms, nil
	}
	c.mu.RUnlock()

	sfKey := tenantID.String() + ":" + userID.String()
	val, err, _ := c.sf.Do(sfKey, func() (any, error) {
		c.mu.RLock()
		currentVer := c.tenantVersion[tenantID]
		if entry, ok := c.entries[key]; ok && entry.version == currentVer && c.nowFn().Before(entry.expiresAt) {
			c.mu.RUnlock()
			return entry.perms, nil
		}
		c.mu.RUnlock()

		list, err := loader(ctx, tenantID, userID)
		if err != nil {
			return nil, err
		}
		set := sliceToSet(list)

		c.mu.Lock()
		// Re-read tenantVersion after loader returns; if invalidated mid-flight, do not cache stale data.
		latestVer := c.tenantVersion[tenantID]
		if latestVer == currentVer {
			c.entries[key] = permCacheEntry{
				perms:     set,
				version:   latestVer,
				expiresAt: c.nowFn().Add(c.ttl),
			}
		}
		c.mu.Unlock()

		return set, nil
	})
	if err != nil {
		return nil, err
	}
	return val.(map[string]struct{}), nil
}

// InvalidateUser removes cached permissions for a specific user within a tenant.
func (c *MemoryCache) InvalidateUser(tenantID, userID uuid.UUID) {
	c.mu.Lock()
	delete(c.entries, permCacheKey{tenantID: tenantID, userID: userID})
	c.mu.Unlock()
}

// InvalidateTenant bumps the tenant epoch so all cached entries for that tenant miss immediately.
func (c *MemoryCache) InvalidateTenant(tenantID uuid.UUID) {
	c.mu.Lock()
	c.tenantVersion[tenantID]++
	c.mu.Unlock()
}

func sliceToSet(items []string) map[string]struct{} {
	set := make(map[string]struct{}, len(items))
	for _, item := range items {
		set[item] = struct{}{}
	}
	return set
}
