package splash

// Typed view of GET /status (docs/api.md §Status, readiness and metrics).
// Fields tolerate absence: the server may hide native fields while the
// engine is unavailable, and counters reset on engine restart.

type Status struct {
	Requests struct {
		Submitted int64 `json:"submitted"`
		Completed int64 `json:"completed"`
		Cancelled int64 `json:"cancelled"`
		Failed    int64 `json:"failed"`
	} `json:"requests"`
	ActiveRequests []ActiveRequest `json:"active_requests"`
	MemoryActual   struct {
		CurrentBytes int64 `json:"current_bytes"`
		PeakBytes    int64 `json:"peak_bytes"`
	} `json:"memory_actual"`
	Weights struct {
		IdleReleaseSeconds *float64 `json:"idle_release_seconds"` // null = off
		Released           bool     `json:"released"`
		Restoring          bool     `json:"restoring"`
		Restores           int64    `json:"restores"`
		RestoreFailures    int64    `json:"restore_failures"`
	} `json:"weights"`
	Metrics struct {
		DecodeTokensPerSecond *float64             `json:"decode_tokens_per_second"`
		DecodeGapMS           *Distribution        `json:"decode_gap_ms"`
		TTFTPartsMS           map[string]*DistLike `json:"ttft_parts_ms"`
	} `json:"metrics"`
	Latency struct {
		HTTPTTFT *Distribution `json:"http_ttft"`
	} `json:"latency"`
	Scheduler struct {
		DecodeGapTargetMS *float64 `json:"decode_gap_target_ms"`
	} `json:"scheduler"`
	MemoryGovernor struct {
		Accounts []MemoryAccount `json:"accounts"`
		Owed     struct {
			Bytes      int64   `json:"bytes"`
			ToClaims   int64   `json:"to_claims_bytes"`
			OldestMS   float64 `json:"oldest_ms"`
		} `json:"owed"`
		Claims struct {
			Waiting  int `json:"waiting"`
			Bytes    int64 `json:"bytes"`
			OldestMS float64 `json:"oldest_ms"`
		} `json:"claims"`
	} `json:"memory_governor"`
	Disk struct {
		ReadBytes             int64 `json:"read_bytes"`
		SpilledKVReadBytes    int64 `json:"spilled_kv_read_bytes"`
		WeightsReadBytes      int64 `json:"weights_read_bytes"`
		WrittenLastHourBytes  int64 `json:"written_last_hour_bytes"`
		WrittenLastDayBytes   int64 `json:"written_last_day_bytes"`
	} `json:"disk"`
	MaximumContextTokens int64  `json:"maximum_context_tokens"`
	ThermalState         string `json:"thermal_state"`
	Vision               bool   `json:"vision"`
	Capabilities         struct {
		MaxContextTokens int64 `json:"max_context_tokens"`
	} `json:"capabilities"`
	Transport struct {
		Recovering bool   `json:"recovering"`
		Stopped    bool   `json:"stopped"`
		Error      string `json:"error"`
	} `json:"transport"`
	Console struct {
		DroppedLines int64 `json:"dropped_lines"`
	} `json:"console"`
}

// ActiveRequest is one request the engine holds.
type ActiveRequest struct {
	ID              int64   `json:"id"`
	Phase           string  `json:"phase"` // queued | waiting_resources | waiting_prefix | prefill | decode | waiting_mask
	Priority        int     `json:"priority"`
	PromptTokens    int64   `json:"prompt_tokens"`
	PromptProcessed int64   `json:"prompt_processed"`
	GeneratedTokens int64   `json:"generated_tokens"`
	MaxNewTokens    *int64  `json:"max_new_tokens"`
	KVMode          *string `json:"kv_mode"` // resident | spill
	AgeMS           float64 `json:"age_ms"`
}

// Distribution matches metrics.decode_gap_ms and friends.
type Distribution struct {
	P50     *float64 `json:"p50"`
	P95     *float64 `json:"p95"`
	P99     *float64 `json:"p99"`
	Max     *float64 `json:"max"`
	TotalMS float64  `json:"total_ms"`
	Samples int64    `json:"samples"`
}

// DistLike covers ttft_parts_ms entries (same shape as Distribution).
type DistLike = Distribution

// MemoryAccount is one account of the engine's memory ledger.
type MemoryAccount struct {
	Name         string  `json:"name"`
	FloorBytes   int64   `json:"floor_bytes"`
	CurrentBytes int64   `json:"current_bytes"`
	CapBytes     *int64  `json:"cap_bytes"`
	UnitBytes    *int64  `json:"unit_bytes"`
	Grows        int64   `json:"grows"`
	Shrinks      int64   `json:"shrinks"`
}

// ModelInfo is one entry of GET /v1/models.
type ModelInfo struct {
	ID     string `json:"id"`
	Served bool   `json:"served"`
}
