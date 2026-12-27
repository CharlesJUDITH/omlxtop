package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

func commas(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// count shortens large token counts: 12,400 then 1.24M.
func count(n int64) string {
	switch {
	case n < 100_000:
		return commas(n)
	case n < 1_000_000:
		return fmt.Sprintf("%.0fk", float64(n)/1e3)
	case n < 1_000_000_000:
		return trim(float64(n)/1e6) + "M"
	}
	return trim(float64(n)/1e9) + "B"
}

func trim(v float64) string {
	switch {
	case v >= 100:
		return fmt.Sprintf("%.0f", v)
	case v >= 10:
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

// speed is tokens per second: one decimal while small, whole when large.
func speed(v float64) string {
	if v < 99.95 {
		return fmt.Sprintf("%.1f", v)
	}
	return commas(int64(math.Round(v)))
}

// bigSpeedText is speed with at most five signs, for the big digits.
func bigSpeedText(v float64) string {
	if v >= 9999.5 {
		return fmt.Sprintf("%.1fk", v/1000)
	}
	return speed(v)
}

// size is memory in GB, counted as macOS and oMLX do for memory: 1024³ bytes.
func size(b int64) string {
	g := float64(b) / (1 << 30)
	switch {
	case b <= 0:
		return "0 GB"
	case g < 0.1:
		return fmt.Sprintf("%.0f MB", float64(b)/(1<<20))
	case g < 100:
		return fmt.Sprintf("%.1f GB", g)
	}
	return fmt.Sprintf("%.0f GB", g)
}

func seconds(s float64) string {
	switch {
	case s < 0:
		return "0s"
	case s < 9.95:
		return fmt.Sprintf("%.1fs", s)
	case s < 60:
		return fmt.Sprintf("%.0fs", s)
	}
	return long(time.Duration(s * float64(time.Second)))
}

func long(d time.Duration) string {
	s := int(d.Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	case s < 86400:
		return fmt.Sprintf("%dh %02dm", s/3600, s%3600/60)
	}
	return fmt.Sprintf("%dd %dh", s/86400, s%86400/3600)
}

func ordinal(n int) string {
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			return fmt.Sprintf("%dst", n)
		case 2:
			return fmt.Sprintf("%dnd", n)
		case 3:
			return fmt.Sprintf("%drd", n)
		}
	}
	return fmt.Sprintf("%dth", n)
}

// bare drops the owner in front of a model's name.
func bare(id string) string {
	if i := strings.LastIndex(id, "/"); i >= 0 && i < len(id)-1 {
		return id[i+1:]
	}
	return id
}
