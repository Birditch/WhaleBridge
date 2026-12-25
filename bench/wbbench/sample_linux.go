package main

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"strings"
)

// The kernel exports process times in USER_HZ, which is 100 on every Linux
// architecture Go supports.
const userHZ = 100

func readUsage(pid int) (usage, error) {
	dir := "/proc/" + strconv.Itoa(pid)
	stat, err := os.ReadFile(dir + "/stat")
	if err != nil {
		return usage{}, err
	}
	// The command name may contain spaces, fields are counted after it.
	f := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
	if len(f) < 20 || f[0] == "Z" {
		return usage{}, errors.New("process is gone")
	}
	user, _ := strconv.ParseFloat(f[11], 64)
	system, _ := strconv.ParseFloat(f[12], 64)
	threads, _ := strconv.Atoi(f[17])
	u := usage{CPU: (user + system) / userHZ, Threads: threads, RSS: -1, Peak: -1, FDs: -1}
	if status, err := os.ReadFile(dir + "/status"); err == nil {
		for _, row := range strings.Split(string(status), "\n") {
			k, v, _ := strings.Cut(row, ":")
			if k == "VmRSS" || k == "VmHWM" {
				n, _ := strconv.ParseInt(strings.Fields(v)[0], 10, 64)
				if k == "VmRSS" {
					u.RSS = n
				} else {
					u.Peak = n
				}
			}
		}
	}
	if fds, err := os.ReadDir(dir + "/fd"); err == nil {
		u.FDs = len(fds)
	}
	return u, nil
}
