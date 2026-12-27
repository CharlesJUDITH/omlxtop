package track

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"time"
)

var logColumns = []string{"ended", "model", "request", "prompt_tokens", "waited_s", "read_s", "written_tokens", "wrote_s", "tokens_per_second"}

// Log keeps finished requests in a CSV file, one line each, across starts.
type Log struct {
	f   *os.File
	err error
}

// OpenLog opens or makes the file at path. It also gives the newest requests in
// it, newest first. A file that holds something else is left alone.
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
	if head, err := r.Read(); err != nil || !slices.Equal(head, logColumns) {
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
		// A line cut short by a crash is skipped.
		if q, ok := parseRow(row); err == nil && ok {
			done = append(done, q)
		}
		if len(done) > 2*keepDone {
			done = slices.Clone(done[len(done)-keepDone:])
		}
	}
	if raw[len(raw)-1] != '\n' {
		if _, err := f.WriteString("\n"); err != nil {
			return fail(fmt.Errorf("the history file can't be written: %w", err))
		}
	}
	done = done[max(0, len(done)-keepDone):]
	slices.Reverse(done)
	return l, done, nil
}

func parseRow(row []string) (r Request, ok bool) {
	if len(row) != len(logColumns) {
		return r, false
	}
	var errs [6]error
	r.Model, r.ID = row[1], row[2]
	r.End, errs[0] = time.Parse(time.RFC3339, row[0])
	r.Prompt, errs[1] = strconv.Atoi(row[3])
	r.Waited, errs[2] = strconv.ParseFloat(row[4], 64)
	r.Read, errs[3] = strconv.ParseFloat(row[5], 64)
	r.Tokens, errs[4] = strconv.Atoi(row[6])
	r.Wrote, errs[5] = strconv.ParseFloat(row[7], 64)
	return r, errors.Join(errs[:]...) == nil
}

// Add writes one finished request.
func (l *Log) Add(r Request) {
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	prompt := r.Prompt
	if prompt == 0 {
		prompt = r.ReadTotal
	}
	l.write([]string{r.End.Format(time.RFC3339), r.Model, r.ID, strconv.Itoa(prompt), num(r.Waited), num(r.Read),
		strconv.Itoa(r.Tokens), num(r.Wrote), num(r.AvgTPS())})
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
