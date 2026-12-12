-- Lists decisions by type and time.
ALTER TABLE board_decisions ADD KEY board_decisions_recent (decision, created_at, seq);
