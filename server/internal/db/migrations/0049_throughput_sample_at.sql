-- Every session end prunes samples older than the log's retention by time.
CREATE INDEX throughput_sample_at ON throughput_sample(at);
