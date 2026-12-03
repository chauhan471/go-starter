-- name: InsertJobEmails :copyfrom
INSERT INTO emails (job_id, email, status)
VALUES ($1, $2, $3);

-- name: UpdateEmailStatus :exec
UPDATE emails
SET status = $3, updated_at = now()
WHERE job_id = $1 AND email = $2;

-- name: ListEmailsByJob :many
SELECT job_id, email, status, inserted_at, updated_at
FROM emails
WHERE job_id = $1
ORDER BY inserted_at ASC, email ASC;
