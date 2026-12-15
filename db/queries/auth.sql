-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (id, tenant_id, user_id, token_hash, expires_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetRefreshTokenByHash :one
SELECT *
FROM refresh_tokens
WHERE token_hash = $1;

-- name: RevokeRefreshToken :execrows
UPDATE refresh_tokens
SET
    revoked_at     = NOW(),
    replaced_by_id = sqlc.narg('replaced_by_id')::uuid
WHERE id = sqlc.arg('id')
  AND revoked_at IS NULL;

-- name: RevokeRefreshTokenByHash :execrows
UPDATE refresh_tokens
SET revoked_at = NOW()
WHERE token_hash = $1
  AND revoked_at IS NULL;

-- name: RevokeUserTenantRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = NOW()
WHERE tenant_id = $1
  AND user_id = $2
  AND revoked_at IS NULL;
