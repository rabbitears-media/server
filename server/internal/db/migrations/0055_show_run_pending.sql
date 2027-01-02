-- The profiles whose shows are still to be given the runs their Home showed
-- before shows had any, which the next start does and then empties this
-- (service.StartShowRuns). A profile made later is never added.
CREATE TABLE show_run_pending (
  account_id BLOB NOT NULL PRIMARY KEY REFERENCES account(id) ON DELETE CASCADE
);
INSERT INTO show_run_pending (account_id) SELECT id FROM account;
