-- WorkBuddy's private key-value state. The service owns this namespace; no
-- other feature reads or writes it.
CREATE TABLE workbuddy_state (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
