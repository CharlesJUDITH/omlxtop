// Package omlx reads what a running oMLX server says about itself.
//
// It only ever sends GET requests. Field names follow oMLX's own JSON. A field
// that an older or newer oMLX leaves out stays at its zero value, or nil where
// zero would be a believable number.
package omlx

import "time"

// Access says how much the server lets us see.
type Access int

const (
	Down   Access = iota // no answer
	Health               // only /health, which needs no key
	Basic                // /api/status, which any key opens
	Full                 // the admin API, which needs the main key
)

func (a Access) String() string {
	return [...]string{"down", "health", "basic", "full"}[a]
}

// HealthReply is GET /health.
type HealthReply struct {
	Status     string `json:"status"`
	PID        int    `json:"pid"`
	EnginePool *struct {
		ModelCount   int   `json:"model_count"`
		LoadedCount  int   `json:"loaded_count"`
		FinalCeiling int64 `json:"final_ceiling"`
		ModelMemory  int64 `json:"current_model_memory"`
	} `json:"engine_pool"`
}

// Status is GET /api/status.
type Status struct {
	Version       string   `json:"version"`
	Uptime        float64  `json:"uptime_seconds"`
	LoadedModels  []string `json:"loaded_models"`
	Active        int      `json:"active_requests"`
	Waiting       int      `json:"waiting_requests"`
	MemUsed       int64    `json:"model_memory_used"`
	MemMax        int64    `json:"model_memory_max"`
	Requests      int64    `json:"total_requests"`
	PromptTokens  int64    `json:"total_prompt_tokens"`
	OutputTokens  int64    `json:"total_completion_tokens"`
	CachedTokens  int64    `json:"total_cached_tokens"`
	CachePercent  float64  `json:"cache_efficiency"`
	AvgPrefillTPS float64  `json:"avg_prefill_tps"`
	AvgOutputTPS  float64  `json:"avg_generation_tps"`
}

// Activity is the "active_models" object of GET /admin/api/activity.
type Activity struct {
	Models   []Model  `json:"models"`
	MemUsed  int64    `json:"model_memory_used"`
	MemMax   int64    `json:"model_memory_max"`
	Pressure Pressure `json:"memory_pressure"`
	Active   int      `json:"total_active_requests"`
	Waiting  int      `json:"total_waiting_requests"`
}

// Pressure is how close oMLX is to its own memory limit.
type Pressure struct {
	Enabled bool   `json:"enabled"`
	Current int64  `json:"current_bytes"`
	Soft    int64  `json:"soft_bytes"`
	Hard    int64  `json:"hard_bytes"`
	Level   string `json:"pressure_level"` // ok, soft or hard
}

// Model is one loaded or loading model, with its live requests.
type Model struct {
	ID            string   `json:"id"`
	EstimatedSize int64    `json:"estimated_size"`
	ActualSize    int64    `json:"actual_size"`
	Pinned        bool     `json:"pinned"`
	Loading       bool     `json:"is_loading"`
	LoadElapsed   *float64 `json:"loading_elapsed_seconds"`
	LoadEstimate  *float64 `json:"loading_estimated_seconds"`
	LoadRemaining *float64 `json:"loading_remaining_seconds_estimate"`
	Active        int      `json:"active_requests"`
	WaitingCount  int      `json:"waiting_requests"`
	Waiting       []Wait   `json:"waiting"`
	Activities    []Task   `json:"activities"`
	Prefilling    []Read   `json:"prefilling"`
	Generating    []Write  `json:"generating"`
	Idle          *float64 `json:"idle_seconds"`
	TTL           *float64 `json:"ttl_remaining_seconds"`
}

// Size is the measured size once oMLX has one, else its estimate.
func (m Model) Size() int64 {
	if m.ActualSize > 0 {
		return m.ActualSize
	}
	return m.EstimatedSize
}

// Wait is a request in the queue.
type Wait struct {
	ID           string  `json:"request_id"`
	Position     int     `json:"queue_position"`
	Elapsed      float64 `json:"elapsed_seconds"`
	PromptTokens int     `json:"prompt_tokens"`
}

// Read is a request whose prompt is being read (prefill).
type Read struct {
	ID        string   `json:"request_id"`
	Processed int      `json:"processed"`
	Total     int      `json:"total"`
	Speed     float64  `json:"speed"`
	ETA       *float64 `json:"eta"`
	Elapsed   float64  `json:"elapsed"`
	Phase     string   `json:"phase"`
	Detail    string   `json:"detail"`
	Cached    int      `json:"cached_tokens"`
}

// Write is a request that is producing tokens.
type Write struct {
	ID           string   `json:"request_id"`
	Elapsed      *float64 `json:"elapsed_seconds"`
	Tokens       int      `json:"generated_tokens"`
	TPS          float64  `json:"tokens_per_second"`
	LastActivity *float64 `json:"last_activity_age_seconds"`
	PromptTokens int      `json:"prompt_tokens"`
	MaxTokens    *int     `json:"max_tokens"`
}

// Young says that an answer has only just begun. oMLX then divides a token or
// two by a few milliseconds, which can come out as hundreds of tokens a second.
func (w Write) Young() bool { return w.Elapsed != nil && *w.Elapsed < 0.25 }

// Rate is the writing speed, or 0 while it's too early to tell.
func (w Write) Rate() float64 {
	if w.Young() {
		return 0
	}
	return w.TPS
}

// Task is work without a token stream, such as embeddings or speech.
type Task struct {
	ID      string   `json:"request_id"`
	Kind    string   `json:"kind"`
	Detail  string   `json:"detail"`
	Elapsed *float64 `json:"elapsed_seconds"`
	Items   *int     `json:"total_items"`
}

// Stats is GET /admin/api/stats, for the time since the server started
// (scope=session) or since oMLX was installed (scope=alltime).
type Stats struct {
	Requests      int64   `json:"total_requests"`
	PromptTokens  int64   `json:"total_prompt_tokens"`
	OutputTokens  int64   `json:"total_completion_tokens"`
	CachedTokens  int64   `json:"total_cached_tokens"`
	CachePercent  float64 `json:"cache_efficiency"`
	AvgPrefillTPS float64 `json:"avg_prefill_tps"`
	AvgOutputTPS  float64 `json:"avg_generation_tps"`
	Uptime        float64 `json:"uptime_seconds"`
	Cache         Cache   `json:"runtime_cache"`
	// Activity is here so that an oMLX without /admin/api/activity still works.
	Activity *Activity `json:"active_models"`
}

// Cache is how full the prompt caches are.
type Cache struct {
	HotBytes  int64 `json:"hot_cache_size_bytes"`
	HotMax    int64 `json:"hot_cache_max_bytes"`
	DiskBytes int64 `json:"total_size_bytes"`
	DiskMax   int64 `json:"disk_max_bytes"`
	DiskFiles int64 `json:"total_num_files"`
	// DiskGone says that the folder for the SSD cache can't be used.
	DiskGone bool         `json:"ssd_cache_unavailable"`
	Models   []ModelCache `json:"models"`
}

// ModelCache is what the prompt cache did for one loaded model since it was
// loaded. It counts in blocks, pieces of a prompt of a fixed size. A counter that
// this oMLX doesn't have is nil.
type ModelCache struct {
	ID         string `json:"id"`
	BlockSize  int64  `json:"block_size"`
	HotBytes   int64  `json:"hot_cache_size_bytes"`
	DiskBytes  int64  `json:"total_size_bytes"`
	Hits       *int64 `json:"hits"`
	Misses     *int64 `json:"misses"`
	HotHits    *int64 `json:"hot_cache_hits"`
	Saves      *int64 `json:"saves"`
	Evictions  *int64 `json:"evictions"`
	HotEvicted *int64 `json:"hot_cache_evictions"`
	Errors     *int64 `json:"errors"`
	Dropped    *int64 `json:"ssd_write_drops"`
}

// Usage is GET /admin/api/usage, the hourly record oMLX keeps.
type Usage struct {
	Start   string       `json:"start"` // with the server's offset from UTC
	Enabled bool         `json:"enabled"`
	Totals  UsageSum     `json:"totals"`
	Models  []UsageModel `json:"models"`
	Heatmap []struct {
		Date   string  `json:"date"`
		Tokens []int64 `json:"tokens"` // one for each hour
	} `json:"heatmap"`
	Daily []UsageDay `json:"daily"`
}

// UsageSum adds up requests. The speeds are nil without any.
type UsageSum struct {
	Requests     int64    `json:"requests"`
	PromptTokens int64    `json:"prompt_tokens"`
	OutputTokens int64    `json:"completion_tokens"`
	CachedTokens int64    `json:"cached_tokens"`
	Tokens       int64    `json:"total_tokens"`
	CacheShare   float64  `json:"cache_efficiency"` // of 1
	WriteTPS     *float64 `json:"generation_tps"`
	ReadTPS      *float64 `json:"prefill_tps"`
	AvgSeconds   *float64 `json:"average_request_seconds"`
}

// UsageModel and UsageDay are the sums of one model and of one day.
type UsageModel struct {
	ID string `json:"model_id"`
	UsageSum
}
type UsageDay struct {
	Date string `json:"date"`
	UsageSum
}

// ModelInfo is one row of GET /v1/models/status.
type ModelInfo struct {
	ID            string `json:"id"`
	Loaded        bool   `json:"loaded"`
	Loading       bool   `json:"is_loading"`
	EstimatedSize int64  `json:"estimated_size"`
	ActualSize    int64  `json:"actual_size"`
	Pinned        bool   `json:"pinned"`
	EngineType    string `json:"engine_type"`
	ModelType     string `json:"model_type"`
	ContextLength int    `json:"model_context_length"`
	MaxContext    int    `json:"max_context_window"`
}

// Snapshot is everything known at one moment. Pointers are nil until the first
// good answer, and keep the last good answer after a failed one.
type Snapshot struct {
	At       time.Time // when Activity (or Status) was last read
	Access   Access
	Failing  bool // Access is Down, yet /health answers: oMLX runs, but its live page fails
	URL      string
	Error    string // what went wrong last, never holding a key
	Hint     string // what the person can do about it
	Latency  time.Duration
	Health   *HealthReply
	Status   *Status
	Activity *Activity
	Stats    *Stats
	AllTime  *Stats
	Models   []ModelInfo
	PerModel map[string]Stats
	Week     *Usage // the last 7 days
	Month    *Usage // the last 30

	// Events are the newest from oMLX's log, oldest first. EventsSeen counts all
	// there ever were, so that whoever looks can tell which are new.
	Events     []Event
	EventsSeen int
	LogRead    bool   // the log could be read the last time
	LogProblem string // else why not, empty before the first try
}
