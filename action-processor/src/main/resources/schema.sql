CREATE TABLE IF NOT EXISTS decisions (
    transaction_id TEXT NOT NULL PRIMARY KEY,
    proposal_json TEXT NOT NULL
);
