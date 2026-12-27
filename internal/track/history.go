package track

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

var logColumns = []string{"ended", "model", "request", "prompt_tokens", "waited_s", "read_s", "written_tokens", "wrote_s", "tokens_per_second",
	"read_tokens", "cached_tokens", "joules", "energy_tokens", "server"}

// firstColumns is how many of them the first version wrote.
const firstColumns = 9

// Log keeps finished requests in a CSV file, one line each, across starts.
type Log struct {
	f   *os.File
	err error
}

// OpenLog opens or makes the file at path. It also gives the requests in it,
// oldest first. A file that holds something else is left alone.
func OpenLog(path string) (*Log, []Request, error) {
	// The names of models are the person's own business, so only they can read it.
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("the history file can't be opened: %w", err)
	}
	fail := func(err error) (*Log, []Request, error) {
		_ = f.Close()
		return nil, nil, err
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return fail(fmt.Errorf("the history file can't be read: %w", err))
	}
	l := &Log{f: f}
	if len(raw) == 0 {
		if l.write(logColumns); l.err != nil {
			return fail(fmt.Errorf("the history file can't be written: %w", l.err))
		}
		return l, nil, nil
	}
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	head, err := r.Read()
	old := err == nil && slices.Equal(head, logColumns[:firstColumns])
	if err != nil || !old && !slices.Equal(head, logColumns) {
		return fail(errors.New("that file holds something other than omlxtop's history, so it's left alone"))
	}
	var done []Request
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		var odd *csv.ParseError
		if err != nil && !errors.As(err, &odd) {
			return fail(err)
		}
		if old && len(row) == firstColumns {
			row = append(row, make([]string, len(logColumns)-firstColumns)...)
		}
		// A line cut short by a crash is skipped.
		if q, ok := parseRow(row); err == nil && ok {
			done = append(done, q)
		}
	}
	if old {
		_ = f.Close()
		if err := rewrite(path, done); err != nil {
			return nil, nil, fmt.Errorf("the history file can't be brought up to date: %w", err)
		}
		if l.f, err = os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0); err != nil {
			return nil, nil, fmt.Errorf("the history file can't be opened: %w", err)
		}
		return l, done, nil
	}
	if raw[len(raw)-1] != '\n' {
		if _, err := f.WriteString("\n"); err != nil {
			return fail(fmt.Errorf("the history file can't be written: %w", err))
		}
	}
	return l, done, nil
}

// rewrite gives an older file the columns of today. The old one stays in place
// until the new one is complete.
func rewrite(path string, rs []Request) error {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".omlxtop-history-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already when all went well
	l := &Log{f: f}
	l.write(logColumns)
	for _, r := range rs {
		l.Add(r)
	}
	if err := errors.Join(l.err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func parseRow(row []string) (r Request, ok bool) {
	if len(row) != len(logColumns) {
		return r, false
	}
	ok = true
	whole := func(s string) int {
		v, err := strconv.Atoi(s)
		ok = ok && err == nil
		return v
	}
	num := func(s string) float64 {
		v, err := strconv.ParseFloat(s, 64)
		ok = ok && err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
		return v
	}
	end, err := time.Parse(time.RFC3339, row[0])
	r = Request{End: end, Model: row[1], ID: row[2], Prompt: whole(row[3]), Waited: num(row[4]), Read: num(row[5]),
		Tokens: whole(row[6]), Wrote: num(row[7]), Server: row[13]}
	// Lines from the first version leave these empty.
	if row[9] != "" {
		r.ReadDone, r.Cached, r.Joules, r.EnergyTokens = whole(row[9]), whole(row[10]), num(row[11]), whole(row[12])
	}
	return r, ok && err == nil
}

// Add writes one finished request.
func (l *Log) Add(r Request) {
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	l.write([]string{r.End.Format(time.RFC3339), r.Model, r.ID, strconv.Itoa(r.PromptTokens()), num(r.Waited), num(r.Read),
		strconv.Itoa(r.Tokens), num(r.Wrote), num(r.AvgTPS()),
		strconv.Itoa(r.ReadDone), strconv.Itoa(r.Cached), num(r.Joules), strconv.Itoa(r.EnergyTokens), r.Server})
}

// write adds a line in one step, so that two omlxtops can share a file.
func (l *Log) write(row []string) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write(row)
	w.Flush()
	if _, err := l.f.Write(b.Bytes()); err != nil && l.err == nil {
		l.err = err
	}
}

// Close says whether everything was written.
func (l *Log) Close() error {
	if err := errors.Join(l.err, l.f.Close()); err != nil {
		return fmt.Errorf("some of the history wasn't written: %w", err)
	}
	return nil
}
