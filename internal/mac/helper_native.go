//go:build darwin || applestub

package mac

import (
	"encoding/json"
	"io"
	"time"
)

// Supported says whether this computer has sensors we can read.
const Supported = true

// Helper is the sensor process. It writes one Sample per line until in closes.
//
// The sensors run in a process of their own because they call libraries that
// Apple doesn't document. If a new macOS changes them, this process may crash,
// and the screen carries on with fewer readings.
func Helper(in io.Reader, out io.Writer, every time.Duration) error {
	s, err := openSensors()
	if err != nil {
		return err
	}
	gone := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, in)
		close(gone)
	}()
	enc := json.NewEncoder(out)
	s.read() // sets the starting point for rates
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-gone:
			return nil
		case <-t.C:
			if err := enc.Encode(s.read()); err != nil {
				return nil
			}
		}
	}
}
