package power

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// What macOS prints is read as it is: the power source from the first line,
// the charge from the battery's, the lid from the power management root.
func TestReadingWhatTheSystemSays(t *testing.T) {
	for text, want := range map[string]State{
		"Now drawing from 'AC Power'\n -InternalBattery-0 (id=1234567)\t100%; charged; 0:00 remaining present: true\n": {Known: true},
		"Now drawing from 'AC Power'\n": {Known: true}, // no battery at all
		"Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1234567)\t77%; discharging; 5:23 remaining present: true\n": {Known: true, Battery: true},
		"Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1234567)\t19%; discharging; 0:41 remaining present: true\n": {Known: true, Battery: true, Low: true},
		"Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1234567)\t20%; discharging; (no estimate) present: true\n":  {Known: true, Battery: true},
		"Now drawing from 'AC Power'\n -InternalBattery-0 (id=1234567)\t5%; charging; 2:10 remaining present: true\n":          {Known: true},
		"Now drawing from 'UPS Power'\n -UPS-0 (id=1)\t60%; discharging; 0:30 remaining present: true\n":                       {Known: true},
		"":                     {},
		"pmset: no such thing": {},
	} {
		if got := read(text); got != want {
			t.Fatalf("%q 读成了 %+v，应当是 %+v", text, got, want)
		}
	}
	closed := "+-o IOPMrootDomain  <class IOPMrootDomain, id 0x100000116>\n    {\n      \"AppleClamshellState\" = Yes\n      \"AppleClamshellCausesSleep\" = Yes\n    }\n"
	open := strings.Replace(closed, `"AppleClamshellState" = Yes`, `"AppleClamshellState" = No`, 1)
	if !shut(closed) || shut(open) || shut("") || shut("+-o IOPMrootDomain\n    {\n      \"AppleClamshellCausesSleep\" = Yes\n    }\n") {
		t.Fatal("盖子的开合没有读对")
	}
}

// This computer answers, whatever kind it is.
func TestThisComputerSaysHowItIsPowered(t *testing.T) {
	if s := now(); !s.Known {
		t.Fatal("这台 Mac 没有说出它在用什么电源")
	} else {
		t.Logf("这台电脑：用电池 %v，合着盖子 %v，电量不足 %v", s.Battery, s.Shut, s.Low)
	}
}

// What is asked of macOS is held by the system's own caffeinate, bound to
// this process, and is gone when it is let go of.
func TestHoldingAndLettingGo(t *testing.T) {
	release, ok := hold(Idle)
	if !ok {
		t.Skip("本机没有 caffeinate")
	}
	bound := func() bool {
		out, _ := exec.Command("/usr/bin/pgrep", "-f", "caffeinate -i -w "+strconv.Itoa(syscall.Getpid())).Output()
		return strings.TrimSpace(string(out)) != ""
	}
	asserted := func() bool {
		out, _ := exec.Command("/usr/bin/pmset", "-g", "assertions").Output()
		return strings.Contains(string(out), "caffeinate command-line tool") && strings.Contains(string(out), "PreventUserIdleSystemSleep")
	}
	for end := time.Now().Add(5 * time.Second); !bound() || !asserted(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("没有找到绑定到本进程的 caffeinate，或者系统里没有它的请求")
		}
	}
	if release(); bound() {
		t.Fatal("放手之后 caffeinate 仍在运行")
	}
}
