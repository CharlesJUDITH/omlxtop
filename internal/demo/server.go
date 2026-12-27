package demo

import (
	"encoding/json"
	"net"
	"net/http"
	"time"
)

// The replies are spelled out by hand from oMLX's source instead of reusing the
// client's types, so that a wrong field name in the client shows in the demo and
// the tests.

type obj = map[string]any

func gb(v float64) int64 { return int64(v * gib) }

func (s *Sim) activity() obj {
	var models []obj
	active, waiting := 0, 0
	for i, m := range s.models {
		if !m.loaded {
			continue
		}
		wait, pre, gen := []obj{}, []obj{}, []obj{}
		for _, j := range s.jobs {
			if j.model != i {
				continue
			}
			switch {
			case j.reading:
				total := j.prompt - j.cached
				pre = append(pre, obj{"request_id": j.id, "processed": min(int(j.read), total), "total": total, "speed": j.readTPS,
					"eta": max(0, (float64(total)-j.read)/j.readTPS), "elapsed": s.now.Sub(j.readAt).Seconds(),
					"phase": "prefill", "detail": nil, "cached_tokens": j.cached})
			case j.writing:
				gen = append(gen, obj{"request_id": j.id, "elapsed_seconds": s.now.Sub(j.writeAt).Seconds(),
					"generated_tokens": int(j.wrote), "tokens_per_second": j.writeTPS,
					"last_activity_age_seconds": s.now.Sub(j.lastToken).Seconds(), "prompt_tokens": j.prompt, "max_tokens": 32768})
			default:
				wait = append(wait, obj{"request_id": j.id, "queue_position": len(wait) + 1,
					"elapsed_seconds": s.now.Sub(j.arrived).Seconds(), "prompt_tokens": j.prompt})
			}
		}
		n := len(pre) + len(gen)
		active += n
		waiting += len(wait)
		idle := s.now.Sub(m.lastUsed).Seconds()
		if n+len(wait) > 0 {
			idle = 0
		}
		models = append(models, obj{"id": m.id, "estimated_size": gb(m.size), "actual_size": gb(m.size),
			"pinned": false, "is_loading": false, "loading_elapsed_seconds": nil, "loading_estimated_seconds": nil,
			"loading_remaining_seconds_estimate": nil, "active_requests": n, "waiting_requests": len(wait), "waiting": wait,
			"activities": []obj{}, "prefilling": pre, "generating": gen, "request_abort": true,
			"idle_seconds": idle, "ttl_remaining_seconds": max(0, 900-idle), "cluster": nil})
	}
	used := gb(s.memory())
	return obj{"models": models, "model_memory_used": used, "model_memory_max": gb(38.4),
		"memory_pressure": obj{"enabled": true, "current_bytes": used, "soft_bytes": gb(34.5),
			"hard_bytes": gb(37.2), "pressure_level": "ok"},
		"total_active_requests": active, "total_waiting_requests": waiting}
}

func (s *Sim) stats(id string, scale int) obj {
	var req, prompt, cached, out int
	var rs, ws float64
	for _, m := range s.models {
		if id != "" && m.id != id {
			continue
		}
		req, prompt, cached, out = req+m.requests, prompt+m.prompt, cached+m.cached, out+m.output
		rs, ws = rs+m.readS, ws+m.writeS
	}
	div := func(a, b float64) float64 {
		if b == 0 {
			return 0
		}
		return a / b
	}
	return obj{"total_requests": req * scale, "total_prompt_tokens": prompt * scale, "total_completion_tokens": out * scale,
		"total_cached_tokens": cached * scale, "total_tokens_served": (prompt + out) * scale,
		"cache_efficiency": 100 * div(float64(cached), float64(prompt)),
		"avg_prefill_tps":  div(float64(prompt-cached), rs), "avg_generation_tps": div(float64(out), ws),
		"uptime_seconds": s.now.Sub(s.start).Seconds()}
}

// Handler answers the pages that omlxtop reads. key is the admin key it wants,
// or empty for none.
func (s *Sim) Handler(clock func() time.Time, key string) http.Handler {
	mux := http.NewServeMux()
	page := func(path string, open bool, make func(*http.Request) any) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			if !open && key != "" && r.Header.Get("Authorization") != "Bearer "+key {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(obj{"detail": "Admin authentication required"})
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.advance(clock())
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(make(r))
		})
	}
	page("/health", true, func(*http.Request) any {
		return obj{"status": "healthy", "default_model": s.models[0].id, "mcp": nil, "pid": 4242,
			"engine_pool": obj{"model_count": len(s.models), "loaded_count": 2, "final_ceiling": gb(38.4), "current_model_memory": gb(22.5)}}
	})
	page("/api/status", false, func(*http.Request) any {
		o := s.stats("", 1)
		o["status"], o["version"] = "ok", "0.8.9"
		o["loaded_models"] = []string{s.models[0].id, s.models[1].id}
		o["active_requests"], o["waiting_requests"] = len(s.jobs), 0
		o["model_memory_used"], o["model_memory_max"] = gb(22.5), gb(38.4)
		return o
	})
	page("/admin/api/activity", false, func(*http.Request) any { return obj{"active_models": s.activity()} })
	page("/admin/api/stats", false, func(r *http.Request) any {
		scale := 1
		if r.URL.Query().Get("scope") == "alltime" {
			scale = 97
		}
		o := s.stats(r.URL.Query().Get("model"), scale)
		o["active_models"] = s.activity()
		o["runtime_cache"] = obj{"hot_cache_size_bytes": gb(s.hot), "hot_cache_max_bytes": gb(8),
			"total_size_bytes": gb(s.disk), "disk_max_bytes": gb(100), "total_num_files": 5120, "models": s.caches()}
		return o
	})
	page("/admin/api/logs", false, s.logs)
	page("/admin/api/usage", false, s.usage)
	page("/v1/models/status", false, func(*http.Request) any {
		var l []obj
		for _, m := range s.models {
			l = append(l, obj{"id": m.id, "loaded": m.loaded, "is_loading": false, "estimated_size": gb(m.size),
				"actual_size": gb(m.size), "pinned": false, "engine_type": "batched", "model_type": m.kind,
				"model_context_length": m.context, "max_context_window": min(m.context, 65536)})
		}
		return obj{"models": l, "model_count": len(l)}
	})
	return mux
}

// Serve runs the pretend server on a free port of this computer.
func Serve(s *Sim) (url string, stop func(), err error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: s.Handler(time.Now, ""), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	return "http://" + l.Addr().String(), func() { _ = srv.Close() }, nil
}
