//go:build applestub

package mac

import "os"

// With the applestub tag the sensor code talks to testdata/applestub.c instead
// of macOS, so its calls can be tested on Linux. See stub_test.go.
var (
	libSystem         = os.Getenv("APPLESTUB")
	libCoreFoundation = libSystem
	libIOKit          = libSystem
	libIOReport       = libSystem
)
