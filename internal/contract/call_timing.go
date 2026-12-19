package contract

// CallTiming is private diagnostic metadata. Nil means the phase was not
// observed. A measured interval can round down to zero microseconds.
type CallTiming struct {
	Authentication  *int64        `json:"authentication_us"`
	Authorization   *int64        `json:"authorization_us"`
	Admission       *int64        `json:"admission_us"`
	RequestMapping  *int64        `json:"request_mapping_us"`
	ResponseMapping *int64        `json:"response_mapping_us"`
	DownstreamWrite *int64        `json:"downstream_write_us"`
	Attempts        []CallAttempt `json:"attempts"`
}

// Offsets use request start. FirstByte and Headers are relative to this
// attempt. RetryWait belongs to the attempt that triggered the backoff.
type CallAttempt struct {
	Offset    int64  `json:"offset_us"`
	FirstByte *int64 `json:"first_byte_us"`
	Headers   *int64 `json:"headers_us"`
	Duration  int64  `json:"duration_us"`
	RetryWait *int64 `json:"retry_wait_us"`
	Reused    *bool  `json:"reused"`
	Status    *int   `json:"status"`
	Result    string `json:"result"`
}
