package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"whalebridge/internal/platform"
)

// Profiles are the shell files the install script may have added a PATH line
// to, between its two marker lines.
func Profiles(home string) []string {
	list := []string{filepath.Join(home, ".zshrc"), filepath.Join(home, ".bash_profile"), filepath.Join(home, ".bash_login"), filepath.Join(home, ".profile"), filepath.Join(home, ".bashrc")}
	if dir := os.Getenv("ZDOTDIR"); filepath.IsAbs(dir) && dir != home {
		list = append(list, filepath.Join(dir, ".zshrc"))
	}
	return list
}

const (
	ProfileBegin = "# >>> whale (WhaleBridge) >>>"
	ProfileEnd   = "# <<< whale (WhaleBridge) <<<"
)

// Unprofile takes the install script's block out of a shell file and reports
// whether it found one. Nothing else in the file is touched. A shell file
// that is a link, as with dotfiles kept in a directory of their own, stays a
// link: the file it points to is the one that is edited.
func Unprofile(path string) bool {
	if real, e := filepath.EvalSymlinks(path); e == nil {
		path = real
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return false
	}
	text := string(raw)
	i := strings.Index(text, ProfileBegin)
	j := strings.Index(text, ProfileEnd)
	if i < 0 || j < i {
		return false
	}
	j += len(ProfileEnd)
	if j < len(text) && text[j] == '\n' {
		j++
	}
	// The blank line the script put in front goes too.
	if i > 0 && strings.HasSuffix(text[:i], "\n\n") {
		i--
	}
	st, e := os.Stat(path)
	if e != nil {
		return false
	}
	rest := []byte(text[:i] + text[j:])
	if platform.WriteFile(path, rest, st.Mode().Perm()) == nil {
		return true
	}
	// The directory takes no new file. The file itself may still be written.
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if e != nil {
		return false
	}
	if _, e = f.Write(rest); e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	return e == nil
}

// links finds the links a person starts the program at exe through: the name
// their shell finds, and the path this process was started by. They were made
// for this program, and go when it goes. Every link on the way counts, and
// only a way that ends at exe.
func links(exe string) (found []string) {
	var starts []string
	if raw, e := platform.Executable(); e == nil {
		starts = append(starts, raw)
	}
	if named, e := exec.LookPath("whale"); e == nil {
		if abs, e := filepath.Abs(named); e == nil {
			starts = append(starts, abs)
		}
	}
	for _, start := range starts {
		if real, e := filepath.EvalSymlinks(start); e != nil || real != exe {
			continue
		}
		for hop, n := start, 0; n < 16; n++ {
			st, e := os.Lstat(hop)
			if e != nil || st.Mode()&os.ModeSymlink == 0 {
				break
			}
			if !slices.Contains(found, hop) {
				found = append(found, hop)
			}
			next, e := os.Readlink(hop)
			if e != nil {
				break
			}
			if !filepath.IsAbs(next) {
				next = filepath.Join(filepath.Dir(hop), next)
			}
			hop = filepath.Clean(next)
		}
	}
	return found
}

// Purge takes everything this program put on the computer away again, and
// takes the computer off its owner's account. It reports what it did, line
// by line, what it could not do, and what is left for the person to do. With
// self set the caller is the background service cleaning up after its
// program was uninstalled.
func Purge(ctx context.Context, self bool) (done, trouble, next []string) {
	dir, e := platform.StateDir()
	if e != nil {
		return nil, []string{e.Error()}, nil
	}
	m, opened := OpenMachine(dir)
	switch {
	case errors.Is(opened, ErrLoggedOut):
		if s, e := ReadState(dir); e == nil {
			trouble = append(trouble, "这台电脑已经退出登录，没有密钥可以向门户证明自己。账号里的设备“"+platform.Plain(s.Device.Name)+"”和它的服务还在，不再需要的话请到 "+s.Hub+"/app 移除")
		}
	case opened != nil && !errors.Is(opened, ErrNotEnrolled):
		// What cannot be read cannot sign a request either. The files go all
		// the same, and whoever asked is told what that leaves behind.
		first, _, _ := strings.Cut(opened.Error(), "\n")
		trouble = append(trouble, "这台电脑的登记读不出来（"+first+"），没能通知门户。它如果还在你的账号里，请到门户的网页上移除")
	}
	if m != nil {
		var last error
		for attempt := 0; attempt < 3; attempt++ {
			if last = m.Call(ctx, "/api/v1/device/leave", nil, nil); last == nil || Forgotten(last) {
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
		if last == nil || Forgotten(last) {
			done = append(done, "已从账号里注销这台设备“"+platform.Plain(m.State.Device.Name)+"”，它提供的服务和地址随之失效")
		} else {
			trouble = append(trouble, "没能通知门户（"+last.Error()+"）。这台设备还留在你的账号里，请到 "+m.State.Hub+"/app 手动移除")
		}
		m.Hub.Client.CloseIdleConnections()
	}
	exe, brewed, _ := platform.Program()
	b, e := platform.NewBackground()
	if e == nil && !self {
		installed, running, _ := b.State()
		gone, e := b.Remove(false)
		for _, f := range gone {
			if e != nil {
				done = append(done, "已删除 "+f)
			} else {
				done = append(done, "已停止后台服务并删除 "+f)
			}
		}
		// The machine's own service has no file of this program's to delete:
		// what is taken back is that it runs, and that it starts by itself.
		if e == nil && b.Machine() && (installed || running) {
			done = append(done, "已停止系统级的后台服务，并取消开机启动")
		}
		if e != nil {
			trouble = append(trouble, e.Error())
		}
	}
	logDir := filepath.Dir(platform.LogPathFor(dir))
	// What an interrupted run left lying about goes as well, however new.
	Sweep(dir, exe, brewed, 0)
	gone, left := ClearState(dir)
	if len(left) == 0 {
		platform.DropState()
	}
	if gone {
		done = append(done, "已删除登记和密钥 "+dir)
	}
	if len(left) > 0 {
		trouble = append(trouble, "目录 "+dir+" 里还有不属于本程序的文件（"+platform.Plain(strings.Join(left, "、"))+"），没有删除")
	} else if platform.Exists(dir) {
		trouble = append(trouble, "目录 "+dir+" 没能删除，请手动删除")
	}
	if gone, left = clearDir(logDir, logFiles, nil, false); gone {
		done = append(done, "已删除日志 "+logDir)
	}
	if len(left) > 0 {
		trouble = append(trouble, "目录 "+logDir+" 里还有不属于本程序的文件（"+platform.Plain(strings.Join(left, "、"))+"），没有删除")
	}
	if home, e := os.UserHomeDir(); e == nil {
		for _, f := range Profiles(home) {
			if Unprofile(f) {
				done = append(done, "已从 "+f+" 里去掉安装时加的 PATH 设置")
			}
		}
	}
	switch {
	case self:
	case brewed:
		next = append(next, "程序本身由包管理器安装，请再用它卸载："+platform.RemoveWith(platform.Packaging()))
	case exe != "":
		// A link the program is started through would be left pointing at
		// nothing. It is looked for while there is still something it leads to.
		for _, link := range links(exe) {
			if os.Remove(link) == nil {
				done = append(done, "已删除指向程序的链接 "+link)
			} else {
				trouble = append(trouble, "指向程序的链接 "+link+" 没能删除，请手动删除")
			}
		}
		// The programs an update kept or moved aside are this program's as well.
		_ = os.Remove(PreviousOf(exe))
		_ = os.Remove(asideOf(exe))
		if e := platform.RemoveProgram(exe); e == nil {
			done = append(done, "已删除程序 "+exe)
			if home, e := os.UserHomeDir(); e == nil {
				empty, offPath := platform.LeaveInstallDir(home, filepath.Dir(exe))
				for _, d := range empty {
					done = append(done, "已删除安装时用的空目录 "+d)
				}
				if offPath {
					done = append(done, "已从你的用户 PATH 里去掉这个目录")
				}
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			trouble = append(trouble, "程序 "+exe+" 没能删除，请手动删除")
		}
	}
	if b != nil && self {
		// Last, because launchd ends this process when the service goes.
		_, _ = b.Remove(true)
	}
	return done, trouble, next
}
