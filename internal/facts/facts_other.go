//go:build !darwin && !linux && !windows

package facts

import "whalebridge/internal/hubapi"

func probe() hubapi.Facts { return hubapi.Facts{} }
