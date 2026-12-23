package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func names(t *testing.T, dir string) (list []string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, f := range entries {
		list = append(list, f.Name())
	}
	return list
}

// A directory named with WHALE_HOME may hold more than this program put
// there. Nothing of somebody else's is deleted, and nothing is registered
// with the hub that could not be kept in it.
func TestOnlyOwnFilesAreTouched(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	ctx := context.Background()
	dir, _ := stateDir()
	must(t, os.MkdirAll(filepath.Join(dir, "logs"), 0755))
	must(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0644))
	must(t, os.WriteFile(filepath.Join(dir, "logs", "app.log"), []byte("mine"), 0644))
	must(t, os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("finder"), 0644))
	t.Setenv("WHALE_KEY", r.newKey(alice))
	bridges := func() int {
		var list struct{ Bridges []bridgeJSON }
		r.do(alice, "GET", "/api/v1/bridges", nil, &list)
		return len(list.Bridges)
	}
	o := upOptions{hub: r.base, target: target.l.Addr().String(), foreground: true, say: d.say}
	if _, e := up(ctx, o); e == nil || !strings.Contains(e.Error(), "notes.txt") || !strings.Contains(e.Error(), "logs/app.log") || !strings.Contains(e.Error(), "WHALE_HOME") {
		t.Fatalf("目录里有别人的文件时应当先说明：%v", e)
	}
	if bridges() != 0 {
		t.Fatal("本机存不下登记时不应先去门户登记")
	}
	if got := names(t, dir); !slices.Equal(got, []string{".DS_Store", "logs", "notes.txt"}) {
		t.Fatalf("别人的文件不应被改动：%v", got)
	}

	// Finder's note about the directory is in nobody's way.
	must(t, os.Remove(filepath.Join(dir, "notes.txt")))
	must(t, os.RemoveAll(filepath.Join(dir, "logs")))
	now, e := up(ctx, o)
	must(t, e)
	if !now.Enrolled || bridges() != 1 {
		t.Fatalf("只有 .DS_Store 的目录应当可以登记：%+v", now)
	}

	// Uninstalling takes this program's files and leaves the rest where it is.
	must(t, os.MkdirAll(filepath.Join(dir, "logs"), 0755))
	must(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0644))
	must(t, os.WriteFile(filepath.Join(dir, "logs", "app.log"), []byte("mine"), 0644))
	must(t, os.WriteFile(filepath.Join(dir, "logs", "whale.log"), []byte("ours"), 0600))
	must(t, os.WriteFile(filepath.Join(dir, "logs", "whale.log.1"), []byte("ours"), 0600))
	must(t, os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("finder"), 0644))
	done, trouble := purge(ctx, false)
	if got := names(t, dir); !slices.Equal(got, []string{".DS_Store", "logs", "notes.txt"}) {
		t.Fatalf("卸载后应当只剩别人的文件：%v", got)
	}
	if got := names(t, filepath.Join(dir, "logs")); !slices.Equal(got, []string{"app.log"}) {
		t.Fatalf("日志目录里别人的文件应当留着，自己的应当删除：%v", got)
	}
	if text := strings.Join(trouble, "\n"); !strings.Contains(text, "notes.txt") || !strings.Contains(text, "没有删除") || len(done) == 0 {
		t.Fatalf("卸载应当说明留下了什么：%v / %v", done, trouble)
	}
	if bridges() != 0 {
		t.Fatal("卸载应当从账号里注销")
	}

	// With nothing foreign in it the directory goes, Finder's note included.
	must(t, os.Remove(filepath.Join(dir, "notes.txt")))
	must(t, os.RemoveAll(filepath.Join(dir, "logs")))
	must(t, os.WriteFile(filepath.Join(dir, "join.json"), []byte("{}"), 0600))
	if gone, left := clearState(dir); !gone || len(left) != 0 || exists(dir) {
		t.Fatalf("只剩自己的文件时目录应当一并删除：%v %v", gone, left)
	}
	if gone, left := clearState(dir); gone || len(left) != 0 {
		t.Fatal("不存在的目录没有可清理的")
	}
}

// What the hub has registered and this computer could not keep is taken back.
func TestEnrolmentThatCannotBeKeptIsWithdrawn(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	dir, _ := stateDir()
	approve := r.approve(alice, true, nil)
	d.agree = func(link string) {
		// Between the check of the directory and the enrolment something
		// appears in it that is not this program's.
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0644)
		approve(link)
	}
	_, e := up(context.Background(), upOptions{hub: r.base, target: target.l.Addr().String(), foreground: true, say: d.say})
	if e == nil || !strings.Contains(e.Error(), "已经撤销") {
		t.Fatalf("存不下的登记应当撤销并说明：%v", e)
	}
	var list struct{ Bridges []bridgeJSON }
	if r.do(alice, "GET", "/api/v1/bridges", nil, &list); len(list.Bridges) != 0 {
		t.Fatalf("门户上不应留下没有密钥的电脑：%+v", list.Bridges)
	}
	if got := names(t, dir); !slices.Equal(got, []string{"notes.txt"}) {
		t.Fatalf("别人的文件应当原样留着，本机不留半份登记：%v", got)
	}
}
