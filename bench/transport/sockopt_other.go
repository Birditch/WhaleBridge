//go:build !linux

package main

import (
	"errors"
	"syscall"
)

// The experiments run in Linux containers. Other systems only build the tool to
// merge results and run the unit tests.
func (c Carrier) tune(syscall.Conn) error {
	if c.CC != "" || c.LowAt > 0 || c.Thin {
		return errors.New("socket ablations need Linux")
	}
	return nil
}
