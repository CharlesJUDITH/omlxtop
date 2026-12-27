//go:build !darwin && !applestub

package mac

import (
	"errors"
	"io"
	"time"
)

// Supported says whether this computer has sensors we can read.
const Supported = false

// Helper isn't available away from a Mac.
func Helper(io.Reader, io.Writer, time.Duration) error {
	return errors.New("sensors need a Mac")
}
