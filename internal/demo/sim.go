// Package demo plays the part of an oMLX server and a busy Mac, so that omlxtop
// can be tried anywhere. Every number in it is made up.
package demo

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
)

const gib = 1 << 30

type job struct {
	id                 string
	model              int
	prompt, cached     int
	want               int
	arrived, readAt    time.Time
	writeAt, lastToken time.Time
	read, wrote        float64
	readTPS, writeTPS  float64
	reading, writing   bool
	jitter             float64
}

type model struct {
	id             string
	size           float64 // GiB
	context        int
	kind           string
	readTPS        float64
	writeTPS       float64
	loaded         bool
	loadingSince   time.Time
	lastUsed       time.Time
	requests       int
	prompt, cached int
	output         int
	readS, writeS  float64
}

// Sim is the pretend server.
type Sim struct {
	mu       sync.Mutex
	rnd      *rand.Rand
	now      time.Time
	start    time.Time
	models   []*model
	jobs     []*job
	next     time.Time
	n        int
	gpu, cpu float64
	watts    float64
	temp     float64
	hot      float64 // GiB in the RAM cache
	disk     float64
	log      []string
}

// New makes a server that has already been busy for a few minutes at now.
func New(now time.Time, seed uint64) *Sim {
	start := now.Add(-4 * time.Minute)
	s := &Sim{rnd: rand.New(rand.NewPCG(seed, 42)), now: start, start: start, next: start.Add(time.Second),
		gpu: 3, cpu: 8, watts: 9, temp: 41, hot: 2.1, disk: 38.4}
	s.models = []*model{
		{id: "mlx-community/Qwen4-35B-A3B-4bit", size: 19.6, context: 131072, kind: "llm", readTPS: 1850, writeTPS: 78, loaded: true, lastUsed: start},
		{id: "mlx-community/gemma-3-4b-it-4bit", size: 2.9, context: 131072, kind: "vlm", readTPS: 3900, writeTPS: 121, loaded: true, lastUsed: start},
		{id: "mlx-community/gpt-oss-20b-MXFP4-Q8", size: 11.8, context: 131072, kind: "llm"},
		{id: "mlx-community/Qwen3-Embedding-0.6B-8bit", size: 0.7, context: 32768, kind: "embedding"},
	}
	s.sayStart()
	s.advance(now)
	return s
}

func (s *Sim) advance(to time.Time) {
	const dt = 0.05
	for s.now.Before(to) {
		s.now = s.now.Add(time.Duration(dt * float64(time.Second)))
		s.tick(dt)
	}
}

func (s *Sim) arrive() {
	s.n++
	m := 0
	if s.n%5 == 3 {
		m = 1
	}
	prompt := 900 + int(math.Exp(s.rnd.Float64()*3.3)*900)
	cached := 0
	if s.rnd.Float64() < 0.6 {
		cached = int(float64(prompt) * (0.3 + 0.5*s.rnd.Float64()))
	}
	want := 180 + int(math.Exp(s.rnd.Float64()*2.6)*170)
	s.jobs = append(s.jobs, &job{id: fmt.Sprintf("%08x-5a3e-4c1b-9d2f-%012x", s.rnd.Uint32(), s.n), model: m,
		prompt: prompt, cached: cached, want: want, arrived: s.now, jitter: s.rnd.Float64() * 6})
	s.next = s.now.Add(time.Duration((3 + s.rnd.ExpFloat64()*8) * float64(time.Second)))
	if len(s.jobs) > 3 {
		s.next = s.next.Add(14 * time.Second)
	}
}

func (s *Sim) tick(dt float64) {
	if !s.now.Before(s.next) {
		s.arrive()
	}
	t := s.now.Sub(s.start).Seconds()
	reading := 0
	writers := 0
	for _, j := range s.jobs {
		if j.reading {
			reading++
		}
		if j.writing {
			writers++
		}
	}
	for _, j := range s.jobs {
		if !j.reading && !j.writing && reading == 0 && writers < 3 {
			j.reading, j.readAt = true, s.now
			reading++
		}
	}
	keep := s.jobs[:0]
	for _, j := range s.jobs {
		m := s.models[j.model]
		switch {
		case j.reading:
			m.lastUsed = s.now
			j.readTPS = m.readTPS * (0.93 + 0.1*math.Sin(t*1.3+j.jitter)) / (1 + 0.35*float64(writers))
			j.read += j.readTPS * dt
			m.readS += dt
			if j.read >= float64(j.prompt-j.cached) {
				j.reading, j.writing, j.writeAt = false, true, s.now
				writers++
			}
		case j.writing:
			m.lastUsed = s.now
			share := m.writeTPS / math.Pow(float64(max(writers, 1)), 0.62)
			if reading > 0 {
				share *= 0.72
			}
			share *= 1 - 0.12*math.Min(1, float64(j.prompt)/20000)
			j.writeTPS = share * (0.97 + 0.05*math.Sin(t*2.1+j.jitter) + 0.02*s.rnd.NormFloat64())
			j.wrote += j.writeTPS * dt
			j.lastToken = s.now
			m.writeS += dt
			if j.wrote >= float64(j.want) {
				m.requests++
				m.prompt += j.prompt
				m.cached += j.cached
				m.output += j.want
				s.sayDone(j)
				s.hot = math.Min(7.6, s.hot+float64(j.prompt)/90000)
				s.disk = math.Min(97, s.disk+float64(j.prompt)/40000)
				continue
			}
		}
		keep = append(keep, j)
	}
	s.jobs = keep

	g, c, w := 2.0, 7.0, 8.5
	if reading > 0 {
		g, c, w = 99, 13, 58
	} else if writers > 0 {
		g, c, w = 93, 16, 41+3*float64(writers)
	}
	e := 1 - math.Exp(-dt*3)
	s.gpu += (g - s.gpu) * e
	s.cpu += (c + 3*s.rnd.NormFloat64() - s.cpu) * e
	s.watts += (w - s.watts) * e
	s.temp += (40 + s.watts*0.62 - s.temp) * (1 - math.Exp(-dt/14))
}

func (s *Sim) memory() float64 {
	m := 1.1 + s.hot
	for _, x := range s.models {
		if x.loaded {
			m += x.size
		}
	}
	for _, j := range s.jobs {
		if j.reading || j.writing {
			m += (float64(j.cached) + j.read + j.wrote) / 45000
		}
	}
	return m
}

// Sensors is the pretend Mac.
func (s *Sim) Sensors(now time.Time) mac.Sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.advance(now)
	p := func(v float64) *float64 { return &v }
	i := func(v float64) *int64 { n := int64(v * gib); return &n }
	zero, one := 0, 1
	used := s.memory() + 9.8
	mhz := 1290 + 8*math.Sin(float64(now.UnixMilli())/900)
	if s.gpu < 20 {
		mhz = 444
	}
	rpm := math.Max(0, (s.temp-52)*170)
	return mac.Sample{Chip: "Apple M3 Max", GPUCores: 40, OS: "26.2", Source: "sample data",
		GPUPercent: p(math.Min(100, s.gpu)), GPUMHz: p(mhz), CPUPercent: p(math.Max(1, s.cpu)),
		SystemWatts: p(s.watts), GPUWatts: p(math.Max(0.1, s.watts*0.78-6)), CPUWatts: p(1.4 + s.cpu*0.17),
		GPUTemp: p(s.temp), CPUTemp: p(s.temp - 6), FanRPM: p(rpm), Fans: 2, Thermal: &zero,
		MemTotal: 48 * gib, MemUsed: i(used), MemPressure: &one, SwapUsed: i(0.6), SwapInRate: p(0)}
}
