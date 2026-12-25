//go:build !linux

package main

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
)

// readUsage relies on ps and lsof, which macOS ships. lsof takes tens of
// milliseconds, keep the interval at one second or more.
func readUsage(pid int) (usage, error) {
	id := strconv.Itoa(pid)
	b, err := exec.Command("ps", "-o", "rss=,time=", "-p", id).Output()
	f := strings.Fields(string(b))
	if err != nil || len(f) != 2 {
		return usage{}, errors.New("process is gone")
	}
	rss, _ := strconv.ParseInt(f[0], 10, 64)
	u := usage{RSS: rss, Peak: -1, FDs: -1, Threads: -1}
	for _, part := range strings.Split(f[1], ":") { // [hh:]mm:ss.cc
		v, _ := strconv.ParseFloat(part, 64)
		u.CPU = u.CPU*60 + v
	}
	if b, err := exec.Command("ps", "-M", "-p", id).Output(); err == nil {
		u.Threads = strings.Count(string(b), "\n") - 1
	}
	// lsof -F also prints cwd and txt pseudo descriptors, only numbers count.
	if b, err := exec.Command("lsof", "-nP", "-a", "-p", id, "-Ff").Output(); err == nil {
		u.FDs = 0
		for _, row := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(row, "f") {
				if _, err := strconv.Atoi(row[1:]); err == nil {
					u.FDs++
				}
			}
		}
	}
	return u, nil
}
