-- name: ListAPITestCases :many
SELECT case_key, generation, revision
FROM management.api_test_cases
WHERE api_id = $1 AND archived_at IS NULL
ORDER BY case_key;

-- name: ReadAPITestCase :one
SELECT c.id, c.generation, c.revision, r.definition
FROM management.api_test_cases c
JOIN management.api_test_case_revisions r ON r.case_id = c.id AND r.digest = c.revision
WHERE c.api_id = $1 AND c.case_key = $2 AND c.archived_at IS NULL;
