-- name: CreateJob :one
INSERT INTO jobs (job_id, message)
VALUES ($1, $2)
RETURNING job_id, message, inserted_at, updated_at;

-- name: GetJob :one
SELECT job_id, message, inserted_at, updated_at
FROM jobs
WHERE job_id = $1;

-- name: TouchJobUpdatedAt :exec
UPDATE jobs
SET updated_at = now()
WHERE job_id = $1;

-- name: GetJobProgressSummary :one
SELECT
    j.job_id,
    j.message,
    j.inserted_at,
    j.updated_at,
    COUNT(e.email)::int AS total_emails,
    COUNT(e.email) FILTER (WHERE e.status IN ('success', 'failed'))::int AS sent_emails,
    COUNT(e.email) FILTER (WHERE e.status = 'success')::int AS success_emails,
    COUNT(e.email) FILTER (WHERE e.status = 'failed')::int AS failed_emails
FROM jobs j
LEFT JOIN emails e ON e.job_id = j.job_id
WHERE j.job_id = $1
GROUP BY j.job_id;
