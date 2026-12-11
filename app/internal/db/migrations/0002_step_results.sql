-- The tester's mark on each step of a manual test, in step order: 'pass',
-- 'fail' or '' for a step left unmarked. Empty for automated results.
ALTER TABLE run_test_results
    ADD COLUMN steps text[] NOT NULL DEFAULT '{}'
        CHECK (steps <@ ARRAY['pass', 'fail', '']::text[]);
