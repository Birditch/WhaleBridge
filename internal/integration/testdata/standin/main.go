// Command standin is the program the tests put in the place of another one on
// Windows, where a shell script cannot be started like a program. What it is
// to do is written behind its own last byte: a list of acts, the length of
// that list in eight bytes, and a mark. See standIn in the tests.
package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const mark = "whalebridge-standin"

type act struct {
	Args   []string
	Home   string
	Record string
	Say    string
	Code   int
	Dies   bool
}

func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "standin:", e)
		os.Exit(99)
	}
}

func run(args []string) error {
	self, e := os.Executable()
	if e != nil {
		return e
	}
	raw, e := os.ReadFile(self)
	if e != nil {
		return e
	}
	body, found := strings.CutSuffix(string(raw), mark)
	if !found || len(body) < 8 {
		return fmt.Errorf("nothing to do is written in %s", self)
	}
	end := len(body) - 8
	size := int(binary.BigEndian.Uint64([]byte(body[end:])))
	var acts []act
	if e = json.Unmarshal([]byte(body[end-size:end]), &acts); e != nil {
		return e
	}
	for _, a := range acts {
		if !a.meant(args) {
			continue
		}
		if a.Record != "" {
			if e = record(a.Record, strings.Join(args, "\n")+"\n"); e != nil {
				return e
			}
		}
		fmt.Print(a.Say)
		if a.Dies {
			me, e := os.FindProcess(os.Getpid())
			if e != nil {
				return e
			}
			return me.Kill()
		}
		os.Exit(a.Code)
	}
	return nil
}

// record adds to what earlier starts have left in the file.
func record(file, text string) error {
	f, e := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	if _, e = f.WriteString(text); e != nil {
		_ = f.Close()
		return e
	}
	return f.Close()
}

func (a act) meant(args []string) bool {
	if len(args) < len(a.Args) || a.Home != "" && os.Getenv("WHALE_HOME") != a.Home {
		return false
	}
	for i, want := range a.Args {
		if args[i] != want {
			return false
		}
	}
	return true
}
