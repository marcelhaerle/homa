-- +goose Up
CREATE TABLE check_result_rollups (
    check_id TEXT NOT NULL REFERENCES checks(id) ON DELETE CASCADE,
    bucket_start TEXT NOT NULL,
    total_count INTEGER NOT NULL,
    passed_count INTEGER NOT NULL,
    failed_count INTEGER NOT NULL,
    pass_rate REAL NOT NULL,
    min_response_time_ms INTEGER NOT NULL,
    avg_response_time_ms REAL NOT NULL,
    max_response_time_ms INTEGER NOT NULL,
    PRIMARY KEY (check_id, bucket_start)
);

CREATE INDEX idx_check_result_rollups_bucket_start
    ON check_result_rollups(bucket_start);

CREATE INDEX idx_check_results_checked_at
    ON check_results(checked_at);

-- +goose Down
DROP INDEX IF EXISTS idx_check_results_checked_at;
DROP INDEX IF EXISTS idx_check_result_rollups_bucket_start;
DROP TABLE IF EXISTS check_result_rollups;
