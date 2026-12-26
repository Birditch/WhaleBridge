//go:build !darwin && !linux && !windows

package facts

import (
	"time"

	"whalebridge/internal/hubapi"
)

func probe() hubapi.Facts { return hubapi.Facts{Offset: offsetIn(time.Local, time.Now())} }
