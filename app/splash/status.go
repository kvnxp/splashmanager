package splash

// Typed view of GET /status (docs/api.md §Status, readiness and metrics),
// aligned with the engine's schema_version 8 payload. Fields tolerate
// absence: the server may hide native fields while the engine is
// unavailable, and counters reset on engine restart.

type Status struct {
	Ready                bool    `json:"ready"`
	MemoryPressure       string  `json:"memory_pressure"`
	MaximumContextTokens int64   `json:"maximum_context_tokens"`
	ThermalState         string  `json:"thermal_state"`
	Vision               bool    `json:"vision"`
	ReasoningSwitch      bool    `json:"reasoning_switch"`
	ReasoningEffort      *string `json:"reasoning_effort"` // server --reasoning-effort default; null = per-request
	Admission            struct {
		Waiting int `json:"waiting"`
	} `json:"admission"`
	Loop struct {
		TickHostMS *Distribution `json:"tick_host_ms"`
	} `json:"loop"`
	Instance struct {
		Model     string  `json:"model"`
		StartedAt float64 `json:"started_at"` // unix seconds
	} `json:"instance"`
	Requests struct {
		Submitted int64 `json:"submitted"`
		Completed int64 `json:"completed"`
		Cancelled int64 `json:"cancelled"`
		Failed    int64 `json:"failed"`
	} `json:"requests"`
	ActiveRequests []ActiveRequest `json:"active_requests"`
	Scheduler      struct {
		Queued            int      `json:"queued"`
		WaitingResources  int      `json:"waiting_resources"`
		Prefilling        int      `json:"prefilling"`
		Decoding          int      `json:"decoding"`
		DecodeGapTargetMS *float64 `json:"decode_gap_target_ms"`
	} `json:"scheduler"`
	MemoryActual struct {
		CurrentBytes int64 `json:"current_bytes"`
		PeakBytes    int64 `json:"peak_bytes"`
	} `json:"memory_actual"`
	MemoryGovernor struct {
		ChargedBytes  int64           `json:"charged_bytes"`
		HeadroomBytes int64           `json:"headroom_bytes"`
		Accounts      []MemoryAccount `json:"accounts"`
		Owed          struct {
			Bytes    int64   `json:"bytes"`
			ToClaims int64   `json:"to_claims_bytes"`
			OldestMS float64 `json:"oldest_ms"`
		} `json:"owed"`
		Claims struct {
			Waiting  int     `json:"waiting"`
			Bytes    int64   `json:"bytes"`
			OldestMS float64 `json:"oldest_ms"`
		} `json:"claims"`
	} `json:"memory_governor"`
	KV struct {
		PagesAllocated int64 `json:"pages_allocated"`
		PagesActive    int64 `json:"pages_active"`
		AllocatedBytes int64 `json:"allocated_bytes"`
		ActiveBytes    int64 `json:"active_bytes"`
		Window         struct {
			FullPages int64 `json:"full_pages"`
			SlimPages int64 `json:"slim_pages"`
			SlimBytes int64 `json:"slim_bytes"`
		} `json:"window"`
	} `json:"kv"`
	Cache struct {
		HitRate      *float64 `json:"hit_rate"`
		ReusedTokens int64    `json:"reused_tokens"`
	} `json:"cache"`
	Weights struct {
		IdleReleaseSeconds *float64 `json:"idle_release_seconds"` // null = off
		Released           bool     `json:"released"`
		Restoring          bool     `json:"restoring"`
		Restores           int64    `json:"restores"`
		RestoreFailures    int64    `json:"restore_failures"`
	} `json:"weights"`
	AneFfn  *AneFfn `json:"ane_ffn"`
	Metrics struct {
		DecodeTokensPerSecond  *float64      `json:"decode_tokens_per_second"`
		PrefillTokensPerSecond *float64      `json:"prefill_tokens_per_second"`
		TTFTMS                 *Distribution `json:"ttft_ms"`
		ItlMS                  *Distribution `json:"itl_ms"`
		DecodeGapMS            *Distribution `json:"decode_gap_ms"`
		DraftAcceptanceRate    *float64      `json:"draft_acceptance_rate"`
		DraftedTokens          int64         `json:"drafted_tokens"`
		AcceptedDraftTokens    int64         `json:"accepted_draft_tokens"`
		CurrentDecodeBatch     *LiveBatch    `json:"current_decode_batch"`
		CurrentPrefillBatch    *LiveBatch    `json:"current_prefill_batch"`
		DecodeGapCauses        struct {
			// Named fields on purpose: the payload's "prefill_ms" key is a
			// bare number, so a map[string]GapCause would fail the decode.
			PrefillUnit GapCause `json:"prefill_unit"`
			ClaimWait   GapCause `json:"claim_wait"`
			SSDRead     GapCause `json:"ssd_read"`
			PoolRelease GapCause `json:"pool_release"`
			Replan      GapCause `json:"replan"`
			Other       GapCause `json:"other"`
		} `json:"decode_gap_causes"`
		TTFTPartsMS map[string]*DistLike `json:"ttft_parts_ms"`
	} `json:"metrics"`
	ModelTiming struct {
		Prefill struct {
			LastWallMS float64 `json:"last_wall_ms"`
		} `json:"prefill"`
		Decode struct {
			LastWallMS float64 `json:"last_wall_ms"`
		} `json:"decode"`
	} `json:"model_timing"`
	MemoryPlan struct {
		Device struct {
			DeviceName          string `json:"device_name"`
			GPUCoreCount        int    `json:"gpu_core_count"`
			PhysicalMemoryBytes int64  `json:"physical_memory_bytes"`
		} `json:"device"`
		Model struct {
			MaximumContextTokens int64 `json:"maximum_context_tokens"`
		} `json:"model"`
		Budget struct {
			ContextBounds struct {
				Window   int64  `json:"window"`
				Resident int64  `json:"resident"`
				Spilled  int64  `json:"spilled"`
				Bound    string `json:"bound"` // memory | disk
			} `json:"context_bounds"`
		} `json:"budget"`
	} `json:"memory_plan"`
	Identity struct {
		Cache struct {
			DType string `json:"dtype"`
		} `json:"cache"`
		KV struct {
			Format string `json:"format"`
		} `json:"kv"`
	} `json:"identity"`
	InputModalities []string `json:"input_modalities"`
	HTTP            struct {
		Connections struct {
			Active   int `json:"active"`
			Capacity int `json:"capacity"`
		} `json:"connections"`
		Requests struct {
			Active   int `json:"active"`
			Capacity int `json:"capacity"`
		} `json:"requests"`
	} `json:"http"`
	Disk struct {
		ReadBytes            int64 `json:"read_bytes"`
		SpilledKVReadBytes   int64 `json:"spilled_kv_read_bytes"`
		WeightsReadBytes     int64 `json:"weights_read_bytes"`
		WrittenLastHourBytes int64 `json:"written_last_hour_bytes"`
		WrittenLastDayBytes  int64 `json:"written_last_day_bytes"`
	} `json:"disk"`
	Capabilities struct {
		MaxContextTokens int64 `json:"max_context_tokens"`
	} `json:"capabilities"`
	Transport struct {
		Pending    int    `json:"pending"`
		Recovering bool   `json:"recovering"`
		Stopped    bool   `json:"stopped"`
		Error      string `json:"error"`
	} `json:"transport"`
	// Latency.* are histograms (buckets/count/sum), not distributions.
	Latency struct {
		HTTPTTFT *Histogram `json:"http_ttft"`
	} `json:"latency"`
	Console struct {
		DroppedLines int64 `json:"dropped_lines"`
	} `json:"console"`
}

// ActiveRequest is one request the engine holds.
type ActiveRequest struct {
	ID              int64   `json:"id"`
	Phase           string  `json:"phase"`    // queued | waiting_resources | waiting_prefix | prefill | decode | waiting_mask
	Priority        string  `json:"priority"` // the engine sends "normal"/"high"/... as text
	PromptTokens    int64   `json:"prompt_tokens"`
	PromptProcessed int64   `json:"prompt_processed"`
	GeneratedTokens int64   `json:"generated_tokens"`
	MaxNewTokens    *int64  `json:"max_new_tokens"`
	KVMode          *string `json:"kv_mode"` // resident | spill
	AgeMS           float64 `json:"age_ms"`
}

// Distribution matches metrics.ttft_ms, itl_ms, decode_gap_ms and friends.
type Distribution struct {
	P50     *float64 `json:"p50"`
	P95     *float64 `json:"p95"`
	P99     *float64 `json:"p99"`
	Max     *float64 `json:"max"`
	Total   float64  `json:"total"`
	Samples int64    `json:"samples"`
}

// Histogram is one latency.* entry: bucket counts plus count/sum.
type Histogram struct {
	Buckets map[string]int64 `json:"buckets"`
	Count   int64            `json:"count"`
	Sum     float64          `json:"sum"`
}

// DistLike covers ttft_parts_ms entries (same shape as Distribution).
type DistLike = Distribution

// LiveBatch is one of metrics.current_{decode,prefill}_batch.
type LiveBatch struct {
	Width           int     `json:"width"`
	WallMS          float64 `json:"wall_ms"`
	TokensPerSecond float64 `json:"tokens_per_second"`
	InputTokens     int     `json:"input_tokens"`
	OutputTokens    int     `json:"output_tokens"`
}

// AneFfn is the Neural Engine FFN-split report (schema v8 "ane_ffn"):
// the share of FFN rows offloaded to the ANE plus cumulative counters
// (ane_ms/evaluations grow while the ANE executes; reruns count GPU
// fallbacks). Nil when the engine does not report it.
type AneFfn struct {
	State         string  `json:"state"`
	Share         float64 `json:"share"`
	MinimumRows   int64   `json:"minimum_rows"`
	Reason        string  `json:"reason"`
	SplitCommands int64   `json:"split_commands"`
	Reruns        int64   `json:"reruns"`
	AneMS         float64 `json:"ane_ms"`
	Evaluations   int64   `json:"evaluations"`
}

// GapCause is one entry of metrics.decode_gap_causes.
type GapCause struct {
	Gaps int64   `json:"gaps"`
	MS   float64 `json:"ms"`
}

// MemoryAccount is one account of the engine's memory ledger.
type MemoryAccount struct {
	Name         string `json:"name"`
	FloorBytes   int64  `json:"floor_bytes"`
	CurrentBytes int64  `json:"current_bytes"`
	CapBytes     *int64 `json:"cap_bytes"`
	UnitBytes    *int64 `json:"unit_bytes"`
	Grows        int64  `json:"grows"`
	Shrinks      int64  `json:"shrinks"`
}

// ModelInfo is one entry of GET /v1/models.
type ModelInfo struct {
	ID     string `json:"id"`
	Served bool   `json:"served"`
}
