package demo

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Lines of the log, in the words of oMLX's source.

func (s *Sim) say(level, from, f string, a ...any) {
	s.log = append(s.log, fmt.Sprintf("%s - %s - %s - [-] - %s", s.now.Format("2006-01-02 15:04:05,000"), from, level, fmt.Sprintf(f, a...)))
}

func (s *Sim) sayStart() {
	s.say("INFO", "omlx.process_memory_enforcer", "Process memory enforcer started (tier=balanced, ceiling=38.4GB, interval=1.0s)")
	for _, m := range s.models[:2] {
		s.say("INFO", "omlx.engine_pool", "Loading model: %s", m.id)
		s.say("INFO", "omlx.engine_pool", "Loaded model: %s (actual: %.2f GB, local estimate: %.2f GB, full model: %.2f GB, total: 22.50 GB)", m.id, m.size, m.size, m.size)
	}
}

func (s *Sim) sayDone(j *job) {
	m := s.models[j.model]
	took, wrote := s.now.Sub(j.readAt).Seconds(), s.now.Sub(j.writeAt).Seconds()
	first := j.writeAt.Sub(j.arrived).Seconds()
	reason := "stop"
	if s.n%11 == 0 {
		reason = "length"
	}
	s.say("INFO", "omlx.server", "Chat completion: model=%s, %d tokens in %.2fs (%.1f tok/s), prompt: %d, finish_reason=%s, max_tokens=32768, request_max_tokens=None, stream_model_ttft=%.2fs, stream_visible_ttft=%.2fs",
		m.id, j.want, took, float64(j.want)/wrote, j.prompt, reason, first, first)
	switch {
	case s.n%4 == 0:
		s.say("INFO", "omlx.cache.paged_ssd_cache", "SSD cache evicted %d files to stay within 100.00 GB", 3+s.n%9)
	case s.n%7 == 0:
		s.say("INFO", "omlx.scheduler", "Prefill throttled for %s: chunk 2048 -> 512 (usage 33.90GB vs sizing target 33.10GB)", j.id)
	}
	if s.n%5 == 0 {
		s.say("WARNING", "omlx.server", "POST /v1/chat/completions → 404: Model 'gpt-4o-mini' not found. Available models: %s", m.id)
	}
}

func (s *Sim) logs(r *http.Request) any {
	n, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	l := s.log[max(0, len(s.log)-max(n, 1)):]
	return obj{"logs": strings.Join(l, "\n") + "\n", "total_lines": len(s.log), "log_file": "server.log", "available_files": []string{"server.log"}}
}

func (s *Sim) caches() []obj {
	var out []obj
	for _, m := range s.models[:2] {
		blocks := (m.prompt - m.cached) / 256
		out = append(out, obj{"id": m.id, "block_size": 256, "indexed_blocks": 4096, "num_files": 2560, "total_size_bytes": gb(s.disk * m.size / 23),
			"max_size_bytes": gb(100), "hot_cache_max_bytes": gb(8), "hot_cache_size_bytes": gb(s.hot * m.size / 23), "hits": m.cached / 256,
			"misses": blocks / 3, "evictions": blocks / 5, "saves": blocks, "errors": 0, "ssd_write_drops": 0,
			"hot_cache_hits": m.cached / 400, "hot_cache_evictions": blocks / 9})
	}
	return out
}

// usage makes up a record of the past that looks the same each time.
func (s *Sim) usage(r *http.Request) any {
	days := 7
	if r.URL.Query().Get("range") == "30d" {
		days = 30
	}
	sum := func(tokens float64) obj {
		out := tokens * 0.13
		prompt := tokens - out
		o := obj{"requests": int(tokens / 6800), "prompt_tokens": int(prompt), "completion_tokens": int(out), "cached_tokens": int(prompt * 0.46),
			"total_tokens": int(prompt) + int(out), "cache_efficiency": 0.46, "generation_tps": nil, "prefill_tps": nil, "average_request_seconds": nil}
		if tokens > 0 {
			o["generation_tps"], o["prefill_tps"], o["average_request_seconds"] = 52.4, 1310.0, 17.8
		}
		return o
	}
	y, mo, d := s.now.Date()
	start := time.Date(y, mo, d-days+1, 0, 0, 0, 0, s.now.Location())
	var heat, daily []obj
	total := 0.0
	for i := range days {
		day := start.AddDate(0, 0, i)
		hours, all := make([]int, 24), 0.0
		for h := range hours {
			at := day.Add(time.Duration(h) * time.Hour)
			if at.After(s.now) {
				break
			}
			work := math.Exp(-math.Pow(float64(h)-10.5, 2)/9) + 0.9*math.Exp(-math.Pow(float64(h)-16, 2)/10) + 0.3*math.Exp(-math.Pow(float64(h)-21.5, 2)/3)
			if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
				work *= 0.3
			}
			wave := 0.6 + 0.4*math.Sin(float64(at.YearDay()*31+h*17))
			if v := 190000 * work * wave; v > 9000 {
				hours[h] = int(v)
				all += v
			}
		}
		date := day.Format(time.DateOnly)
		one := sum(all)
		one["date"] = date
		heat, daily = append(heat, obj{"date": date, "tokens": hours}), append(daily, one)
		total += all
	}
	var models []obj
	for i, share := range []float64{0.68, 0.21, 0.11} {
		o := sum(total * share)
		o["model_id"] = s.models[i].id
		o["generation_tps"] = []float64{47.9, 88.2, 61.5}[i]
		models = append(models, o)
	}
	return obj{"range": r.URL.Query().Get("range"), "start": start.Format(time.RFC3339), "enabled": true, "available": true,
		"totals": sum(total), "models": models, "heatmap": heat, "daily": daily}
}
