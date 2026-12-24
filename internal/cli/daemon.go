package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"whalebridge/internal/version"

	"whalebridge/internal/exit"

	"whalebridge/internal/tunnel"

	"whalebridge/internal/platform"
)

// The daemon is what the background service runs: this computer's end of
// every service it offers, and the housekeeping that lets it be left alone
// for years. It keeps what it serves in step with what the hub has, renews
// its certificate, takes a new version when one is published, and takes
// itself out of the system when its program is gone: everything when
// Homebrew uninstalled it, and only the service, with the enrolment kept,
// when the file was merely deleted.

const (
	idleBefore   = time.Minute         // how long no stream may be active before a restart is not noticed
	restartLimit = 24 * time.Hour      // a due restart does not wait for an idle moment longer than this
	absentLimit  = 3 * time.Minute     // a program file missing this long is not in the middle of being replaced
	renewBefore  = 30 * 24 * time.Hour // a certificate is renewed this long before it expires
	renewForce   = 7 * 24 * time.Hour  // and without waiting for an idle moment this close to it
	logLimit     = 4 << 20             // the log is cut back when it grows past this
	logKeep      = 512 << 10           // and this much of its end is kept
	updateEvery  = 6 * time.Hour
	removedAsks  = 3                // how often in a row the hub has to say the computer was removed
	removedSpan  = 10 * time.Minute // and how far apart the first and the last of those have to be
)

// How often the hub is asked what it has of this device. Tests shorten them.
var (
	askEvery    = 5 * time.Minute  // while the relay turns the device away
	haltedEvery = time.Minute      // while something is halted there, or a service does not come up
	syncEvery   = 15 * time.Minute // while all is well
	troubleWait = 10 * time.Second // how long a service may take to come up before the hub is asked about it
)

// placeRetry is how long the service waits before it gives the system
// another go at starting it, when the place of its state is missing.
var placeRetry = 30 * time.Second

// loopEvery is how often the service looks around: at its configuration, at
// its program, at what is due. Tests shorten it.
var loopEvery = 3 * time.Second

// caffeine holds one of the system's power assertions. Tests replace it.
var caffeine = tunnel.Caffeinate

// renewRetry is how soon a renewal that failed is tried again once the
// certificate has run out, or is about to: the time doubles from here up to
// renewRetryMax. Tests shorten it.
var renewRetry, renewRetryMax = 5 * time.Second, 5 * time.Minute

type keeper struct {
	m      *machine
	fleet  *fleet // nil while this computer has no certificate the relay takes
	exe    string
	brewed bool
	sleep  bool        // the configuration lets the computer sleep
	born   os.FileInfo // the program file as it was when this process started

	offline  time.Time         // since when the relay has not had this device
	sync     time.Time         // next time the hub is asked what it has of this device
	halted   map[string]bool   // services the hub has halted: paused, or the allowance is used up
	dirty    bool              // the hub has just been heard: what is served is looked over again
	said     map[string]string // what was last written to the log about a service the hub halted
	lagging  time.Time         // since when a service has not come up
	out      bool              // the hub says this computer's key is no longer its device's
	denied   int               // how often in a row it said the computer was removed
	deniedAt time.Time         // when it first said so
	told     string            // what the hub last said that was worth a line in the log
	absent   time.Time         // since when the program file has been missing
	quiet    time.Time         // since when no stream has been active
	wanted   time.Time         // since when a restart has been due
	look     time.Time         // next look at the program file and the log
	renewal  time.Time         // next attempt to renew the certificate
	update   time.Time         // next look for a new version
	awake    func()            // set while streams hold the computer awake
	mains    func()            // set while the computer is kept from idle sleep on mains power

	job     chan string // set while a new version is being fetched beside the loop; its outcome arrives here
	pending bool        // this process is a new version that has not reached the relay yet
	fine    time.Time   // since when the hub has said, every time it was asked, that nothing is wrong with this computer
	failed  string      // why this start of a new version is given up

	retry   time.Duration // how long the last renewal that failed is waited out before the next
	refused string        // what stood in the way of that renewal, as it was last written to the log
}

func newKeeper(m *machine, sleep bool, exe string, brewed bool) *keeper {
	k := &keeper{m: m, sleep: sleep, exe: exe, brewed: brewed, halted: map[string]bool{}, said: map[string]string{}}
	k.born, _ = os.Stat(k.exe)
	now := time.Now()
	k.update = now.Add(2*time.Minute + time.Duration(rand.Int64N(int64(3*time.Minute))))
	k.renewal = now.Add(time.Minute)
	return k
}

// power follows what the configuration says about sleep, which may change
// while the service runs. On mains power the computer stays reachable, unless
// its owner allows it to sleep. On battery it sleeps as it always did, unless
// someone is connected.
func (k *keeper) power(allow bool) {
	switch {
	case !allow && k.mains == nil:
		if release, ok := caffeine("-s"); ok {
			k.mains = release
		}
	case allow:
		// Nothing is held any longer, what a connection asked for included.
		for _, held := range []*func(){&k.mains, &k.awake} {
			if *held != nil {
				(*held)()
				*held = nil
			}
		}
	}
	k.sleep = allow
}

// recertify asks the hub for a new certificate and decides when it is asked
// again. While the certificate has weeks left, a failure waits for the next
// round, hours away. Once it is about to run out, or has, a failure that may
// pass by itself is tried again after seconds and then minutes, and one that
// somebody has to do something about every few minutes. The log gets a line
// when what stands in the way changes, not one for every try.
func (k *keeper) recertify(ctx context.Context, now time.Time) (renewed bool) {
	pressing := k.m.leaf.NotAfter.Sub(now) < renewForce
	e := k.m.renew(ctx)
	switch {
	case e == nil:
		k.renewal, k.retry, k.refused = now.Add(updateEvery), 0, ""
		log.Print("证书已续期，到期 ", k.m.leaf.NotAfter.UTC().Format("2006-01-02"))
		return true
	case errors.Is(e, errStopped):
		return false
	}
	pause := updateEvery
	if pressing {
		switch reasonOf(e) {
		case "device_removed", "device_revoked", "account_disabled", "unverified", "clock":
			pause, k.retry = askEvery, 0
		default:
			k.retry = min(max(2*k.retry, renewRetry), renewRetryMax)
			pause = k.retry
		}
	}
	k.renewal = now.Add(pause)
	if said := e.Error(); said != k.refused {
		k.refused = said
		log.Print("证书续期没有成功，稍后再试：", e)
	}
	return false
}

// trimLog keeps the service's log file from growing without bound. The file
// stays the same one, because the system holds it open for appending.
func trimLog(path string) {
	st, e := os.Stat(path)
	if e != nil || st.Size() <= logLimit {
		return
	}
	f, e := os.Open(path)
	if e != nil {
		return
	}
	defer f.Close()
	if _, e = f.Seek(-logKeep, io.SeekEnd); e != nil {
		return
	}
	tail, e := io.ReadAll(f)
	if e != nil {
		return
	}
	if i := strings.IndexByte(string(tail), '\n'); i >= 0 {
		tail = tail[i+1:]
	}
	if platform.WriteFile(path+".1", tail, 0600) == nil {
		_ = os.Truncate(path, 0)
	}
}

// What a program file that stays missing means.
const (
	missingUnknown     = iota // nothing can be concluded: a disk that is not mounted, Homebrew at work
	missingDeleted            // somebody deleted or moved the file
	missingUninstalled        // Homebrew uninstalled the formula
)

// missing says what it means that the program file is not there. Only a
// formula Homebrew no longer has, neither a keg nor a link, was uninstalled,
// and only then is the enrolment given up with it. A file that somebody
// deleted takes the service along and nothing else. Where the whole place is
// gone a disk is merely not mounted, and while Homebrew still has a keg of
// the formula it is in the middle of an upgrade.
func (k *keeper) missing() int {
	folder := func(path string) bool {
		st, e := os.Stat(path)
		return e == nil && st.IsDir()
	}
	if !k.brewed {
		if folder(filepath.Dir(k.exe)) {
			return missingDeleted
		}
		return missingUnknown
	}
	prefix, formula, ok := platform.BrewPlace(k.exe)
	if !ok || !folder(prefix) || platform.Exists(filepath.Join(prefix, "Cellar", formula)) || platform.Exists(filepath.Join(prefix, "opt", formula)) {
		return missingUnknown
	}
	return missingUninstalled
}

// current reports whether what is on disk is still the enrolment this process
// was started with: the same device of the same hub, with the same key. And
// whether that could be told at all.
func (k *keeper) current() (same, sure bool) {
	s, e := readState(k.m.dir)
	switch {
	case errors.Is(e, errNotEnrolled):
		return false, true
	case e != nil:
		return false, false
	case s.Device.ID != k.m.state.Device.ID || s.Hub != k.m.state.Hub:
		return false, true
	}
	der := pemBlock(k.m.dir, "identity.crt")
	if der == nil {
		// Signed out: the key and the certificate went together.
		return false, !platform.Exists(filepath.Join(k.m.dir, "identity.crt")) && !platform.Exists(filepath.Join(k.m.dir, "identity.key"))
	}
	leaf, e := x509.ParseCertificate(der)
	if e != nil {
		return false, false
	}
	pub, ok := leaf.PublicKey.(ed25519.PublicKey)
	return ok && pub.Equal(k.m.key.Public()), true
}

// explain writes one line when the hub starts saying something about this
// computer that its owner can act on.
func (k *keeper) explain(e error) {
	why := reasonOf(e)
	if why == k.told {
		return
	}
	switch k.told = why; why {
	case "account_disabled":
		log.Print("门户说这个账号已被停用。登记保留，恢复后自动接上")
	case "unverified":
		log.Print("门户没有认可这台电脑的请求（请确认系统时间正确、whale 是最新版本）。登记保留，稍后再试")
	case "clock":
		log.Print("这台电脑的时钟和服务器相差太多，请校准系统时间。登记保留，稍后再试")
	case "upgrade_required":
		log.Print("门户说这个版本的 whale 太旧，已经不能和它通信。请运行 whale update，或用安装时的办法升级")
	}
}

// automatic reports whether this computer updates itself.
func (k *keeper) automatic() bool { return !k.brewed && k.m.state.Update != "off" }

// reconcile brings this computer in step with what the hub has of it. A
// service the hub no longer has is no longer offered here and goes from
// whale.yaml; one it has halted, by its owner's pause or because the account's
// allowance is used up, is not kept connected until the hub says otherwise;
// and what the hub calls things is what they are called here. was is the
// state the hub was asked about: only what was in it is ever taken out, so
// that a service somebody added while the hub was being asked is not mistaken
// for one that was removed.
func (k *keeper) reconcile(v *statusSeen, was *localState) {
	remote := map[string]*serviceSeen{}
	for i := range v.Device.Services {
		remote[v.Device.Services[i].ID] = &v.Device.Services[i]
	}
	var gone []string
	stale := v.Device.Name != "" && v.Device.Name != was.Device.Name || v.Account != "" && v.Account != was.Account ||
		v.Pool > 0 && v.Pool != was.Pool || tunnel.Addr(v.Relay, false) && v.Relay != was.Relay
	halted := map[string]bool{}
	for _, l := range was.Services {
		r := remote[l.ID]
		if r == nil {
			gone = append(gone, l.ID)
			log.Printf("服务 %s 已经从账号里移除，这台电脑不再接出它", label(l))
			delete(k.said, l.ID)
			continue
		}
		stale = stale || r.Name != l.Name || r.Proto != l.Proto
		why := ""
		switch {
		case r.State == "quota":
			why = "这个账号本月的流量额度已经用完，服务 " + platform.Plain(r.Name) + " 暂停接出，下个月自动恢复"
		case r.Paused || r.State == "paused":
			why = "服务 " + platform.Plain(r.Name) + " 已被暂停，停止接出；恢复后自动接上"
		}
		if why != "" {
			halted[l.ID] = true
		}
		if why != k.said[l.ID] {
			if why == "" {
				why = "服务 " + platform.Plain(r.Name) + " 已经恢复，重新接出"
				delete(k.said, l.ID)
			} else {
				k.said[l.ID] = why
			}
			log.Print(why)
		}
	}
	k.halted, k.dirty = halted, true
	if len(gone) == 0 && !stale {
		return
	}
	e := amend(k.m.dir, func(s *localState) (bool, error) {
		if s.Device.ID != was.Device.ID || s.Hub != was.Hub {
			return false, nil // a new enrolment: this answer is not about it
		}
		changed := false
		s.Services = slices.DeleteFunc(s.Services, func(l localService) bool {
			drop := slices.Contains(gone, l.ID)
			changed = changed || drop
			return drop
		})
		for i := range s.Services {
			l := &s.Services[i]
			if r := remote[l.ID]; r != nil && (r.Name != l.Name || r.Proto != l.Proto) {
				l.Name, l.Proto, changed = r.Name, r.Proto, true
			}
		}
		if v.Device.Name != "" && v.Device.Name != s.Device.Name {
			s.Device.Name, changed = v.Device.Name, true
		}
		if v.Account != "" && v.Account != s.Account {
			s.Account, changed = v.Account, true
		}
		if v.Pool > 0 && v.Pool != s.Pool {
			s.Pool, changed = v.Pool, true
		}
		if tunnel.Addr(v.Relay, false) && v.Relay != s.Relay {
			log.Printf("门户把这台电脑交给了另一台中继：%s（原来是 %s）", v.Relay, s.Relay)
			s.Relay, changed = v.Relay, true
		}
		return changed, nil
	})
	if e != nil {
		log.Print("门户那边的变化没能记进本机的状态：", e)
	}
}

// consult asks the hub what it has of this device and acts on the answer. It
// reports whether the hub vouched for the computer, and whether the process
// should end.
func (k *keeper) consult(ctx context.Context, now time.Time, online bool) (vouched, stop bool) {
	was := k.m.state
	v, e := k.m.status(ctx)
	// Does the hub explain why the relay does not have this device? An
	// account that is switched off, a device that is removed and a request
	// the hub would not check all do, and a hub that cannot be asked settles
	// nothing. Nor does anything need explaining while the certificate has
	// run out. Only when the hub knows the device and has nothing against it
	// is the relay's silence left for the program to answer for.
	switch {
	case e != nil || !k.m.usable(now):
		k.fine = time.Time{}
	case k.fine.IsZero():
		k.fine = now
	}
	vouched = !k.fine.IsZero()
	switch {
	case e == nil:
		k.denied, k.deniedAt, k.out = 0, time.Time{}, false
		k.explain(nil)
		k.reconcile(v, was)
		tunnel.Debugf("已向门户对账：账号里这台设备有 %d 个服务，本机在跑 %d 个，其中 %d 个被停用", len(v.Device.Services), len(k.m.state.Services), len(k.halted))
		return vouched, false
	case revoked(e):
		k.denied, k.deniedAt = 0, time.Time{}
		if !k.out {
			k.out = true
			log.Print("门户说这台电脑的密钥已经不是它那台设备的了：在控制台里被退出登录，或被另一台电脑接替。设备和它的服务都还在账号里，运行 whale login 重新登录即可接上")
			k.fleet.close()
			k.fleet = nil
		}
		return false, false
	case !forgotten(e):
		k.denied, k.deniedAt = 0, time.Time{}
		k.explain(e)
		return false, false
	}
	if k.denied++; k.denied == 1 {
		k.deniedAt = now
		log.Print("门户说这台电脑的登记已被移除。再确认几次，属实就清理本机的登记")
	}
	if k.denied < removedAsks || now.Sub(k.deniedAt) < removedSpan {
		return false, false
	}
	// What is on disk may be a newer enrolment than the one this process was
	// started with. That one is not this process's to throw away.
	switch same, sure := k.current(); {
	case !sure:
		k.denied, k.deniedAt = 0, time.Time{}
		return false, false
	case !same:
		log.Print("本机的登记已经换成新的，重新启动以换用")
	default:
		log.Print("门户确认这台电脑已经从账号里移除：删除本机的登记并停止后台服务。需要时重新运行 whale login")
		clearState(k.m.dir)
		if b, e := platform.NewBackground(); e == nil {
			_, _ = b.Remove(true)
		}
	}
	return false, true
}

// tick does whatever is due and reports whether the process should end, to be
// started again by the system or because it has just removed itself.
func (k *keeper) tick(ctx context.Context, now time.Time) (stop bool) {
	busy := k.fleet.active() > 0
	switch {
	case busy:
		k.quiet = time.Time{}
	case k.quiet.IsZero():
		k.quiet = now
	}
	idle := !k.quiet.IsZero() && now.Sub(k.quiet) >= idleBefore
	// Someone is working on this computer from afar: it does not doze off
	// under them, on battery either.
	if busy && k.awake == nil && !k.sleep {
		if release, ok := caffeine("-i"); ok {
			k.awake = release
		}
	} else if idle && k.awake != nil {
		k.awake()
		k.awake = nil
	}
	// The hub is asked what it has of this device when the computer starts,
	// when something was changed here, every quarter of an hour, and sooner
	// when something is not as it should be: a service that does not come up
	// may have been paused or removed, and a device the relay keeps turning
	// away may have been removed from its owner's account. Only the hub
	// saying so counts for that, and it has to say so several times over ten
	// minutes; then this computer stops trying and forgets its enrolment. The
	// program stays.
	online := k.fleet.online()
	switch {
	case online:
		k.offline, k.denied, k.deniedAt, k.fine = time.Time{}, 0, time.Time{}, time.Time{}
	case k.offline.IsZero():
		k.offline = now
	}
	if late := len(k.fleet.lagging()) > 0; !late {
		k.lagging = time.Time{}
	} else if k.lagging.IsZero() {
		k.lagging = now
		if soon := now.Add(troubleWait); online && soon.Before(k.sync) {
			k.sync = soon
		}
	}
	vouched := false // the hub has just said that nothing is wrong with this computer
	if !now.Before(k.sync) && (online || k.offline.IsZero() || now.Sub(k.offline) >= time.Minute || k.fleet == nil) {
		pause := syncEvery
		switch {
		case !online:
			pause = askEvery
		case len(k.halted) > 0 || !k.lagging.IsZero():
			pause = haltedEvery
		}
		k.sync = now.Add(pause)
		if vouched, stop = k.consult(ctx, now, online); stop {
			return true
		}
		if len(k.halted) > 0 && k.sync.After(now.Add(haltedEvery)) {
			k.sync = now.Add(haltedEvery)
		}
	}
	// A new version has proved itself once the relay has this device. One
	// that runs on without it gives this start up, but only when the hub says
	// that nothing is wrong with the computer, and has said so every time it
	// was asked for ten minutes: the next start counts again, and after the
	// last the old program is put back. Where the hub explains the relay's
	// silence, or cannot be asked, nothing is concluded however long that
	// lasts. The new version stays on trial until the device is let in again.
	if k.pending {
		switch {
		case online:
			k.pending = false
			if to := confirmUpdate(k.m.dir, k.exe); to != "" {
				log.Print("新版本 ", to, " 已经连上服务器，更新完成")
			}
		case vouched && now.Sub(k.fine) >= provingLimit:
			k.failed = "更新后的程序一直连不上服务器，而门户这十分钟里每次都说这台电脑没有问题：结束这次启动"
			return true
		}
	}
	if !now.Before(k.look) {
		k.look = now.Add(20 * time.Second)
		trimLog(platform.LogPathFor(k.m.dir))
		// Someone signed this computer in again, or out, while this process
		// was running: it starts over with what is on disk now. Where a
		// command only renewed the certificate, that one is taken up as it is.
		if same, sure := k.current(); sure && !same {
			log.Print("本机的登记有变化，重新启动以换用")
			return true
		}
		switch st, e := os.Stat(k.exe); {
		case errors.Is(e, os.ErrNotExist):
			if k.absent.IsZero() {
				k.absent = now
			}
			if now.Sub(k.absent) < absentLimit {
				break
			}
			switch k.missing() {
			case missingUninstalled:
				log.Print("本程序已由 Homebrew 卸载：注销这台电脑并清理全部文件")
				purge(ctx, true)
				return true
			case missingDeleted:
				log.Print("程序文件 ", k.exe, " 不见了。这台电脑的登记和密钥都保留，后台服务停止并取消自动启动。重新安装后运行 whale start 即可恢复")
				if b, e := platform.NewBackground(); e == nil {
					_, _ = b.Remove(true)
				}
				return true
			}
		case e == nil:
			k.absent = time.Time{}
			if k.wanted.IsZero() && k.born != nil && (!os.SameFile(st, k.born) || st.Size() != k.born.Size() || !st.ModTime().Equal(k.born.ModTime())) {
				k.wanted = now
				log.Print("程序文件已更新，空闲时换用新版本")
			}
		}
	}
	if !k.wanted.IsZero() && (idle || now.Sub(k.wanted) >= restartLimit) {
		log.Print("重新启动以换用新版本")
		return true
	}
	if left := k.m.leaf.NotAfter.Sub(now); !k.out && !now.Before(k.renewal) && left < renewBefore && (idle || left < renewForce) {
		k.recertify(ctx, now)
	}
	// A new version is fetched and checked beside this loop: a download may
	// take minutes, and the loop is what notices everything else.
	if k.job != nil {
		select {
		case line := <-k.job:
			k.job = nil
			if line != "" {
				log.Print(line)
			}
			k.look = now
		default:
		}
	}
	if !now.Before(k.update) && k.job == nil {
		k.update = now.Add(updateEvery + time.Duration(rand.Int64N(int64(time.Hour))))
		if k.automatic() && k.wanted.IsZero() && !k.pending {
			done, dir, exe := make(chan string, 1), k.m.dir, k.exe
			k.job = done
			go func() { done <- refresh(ctx, dir, exe) }()
		}
	}
	return false
}

// finish waits a moment for a fetch that is still going on. Its context has
// ended by then, so it is on its way out.
func (k *keeper) finish() {
	if k.job == nil {
		return
	}
	select {
	case <-k.job:
	case <-time.After(5 * time.Second):
	}
	k.job = nil
}

// lockRetry is how often a service that found another one at work looks
// whether it is its turn. Tests shorten it.
var lockRetry = 2 * time.Second

// alone waits until this process is the only service of the computer
// enrolled in dir. Two sessions of one user may each start the service; the
// second does not give up, to be started again and again, but waits its
// turn.
func alone(ctx context.Context, dir string) (release func(), err error) {
	path := filepath.Join(dir, "daemon.lock")
	for waiting := false; ; {
		release, ok, e := platform.Hold(path)
		switch {
		case ok:
			return release, nil
		case e != nil:
			return nil, fmt.Errorf("不能在 %s 里建立运行锁，请检查这个目录的权限", dir)
		case !waiting:
			waiting = true
			log.Print("这台电脑的后台服务已经在另一个进程里运行，等它结束后接手")
		}
		select {
		case <-ctx.Done():
			return nil, errStopped
		case <-time.After(lockRetry):
		}
	}
}

// working reports whether a service is at work for the computer enrolled in
// dir, whoever started it: somebody holds the lock a service keeps for as
// long as it runs. Asking takes the lock for an instant when nobody has it;
// a service that starts in that instant waits its turn and tries again.
func working(dir string) bool {
	path := filepath.Join(dir, "daemon.lock")
	if dir == "" || !platform.Exists(path) {
		return false
	}
	release, ok, e := platform.Hold(path)
	if ok {
		release()
	}
	return !ok && e == nil
}

func daemon(ctx context.Context) error {
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	exe, brewed, e := platform.Program()
	if e != nil {
		return e
	}
	return platform.UnderManager(ctx, func(ctx context.Context) error { return daemonIn(ctx, dir, exe, brewed) })
}

// stateDigest names what whale.yaml says right now, so that a change is
// noticed without reading into it.
func stateDigest(dir string) (sum [32]byte) {
	raw, e := os.ReadFile(filepath.Join(dir, stateName))
	if e != nil {
		return sum
	}
	return sha256.Sum256(raw)
}

// daemonIn runs the service of the computer signed in in dir, for the program
// at exe.
func daemonIn(ctx context.Context, dir, exe string, brewed bool) error {
	// First of all, so that a service which ends at once, over and over, does
	// not fill the disk with what it says each time.
	trimLog(platform.LogPathFor(dir))
	enrolled := platform.Exists(filepath.Join(dir, stateName)) || platform.Exists(filepath.Join(dir, "join.json"))
	if !enrolled && !platform.Exists(filepath.Dir(dir)) {
		// The place the enrolment is kept in is not there at all: a disk that
		// is not mounted yet. Nothing is concluded from that.
		select {
		case <-ctx.Done():
		case <-time.After(placeRetry):
		}
		return fmt.Errorf("状态目录 %s 所在的位置不存在（磁盘可能还没有挂载），稍后重试", dir)
	}
	proving := false
	if enrolled {
		release, held := alone(ctx, dir)
		if errors.Is(held, errStopped) {
			return nil
		}
		if held != nil {
			return held
		}
		defer release()
		// Before anything of this version is relied on: it may be a new one
		// that has failed to come up before.
		var reverted bool
		var note string
		if proving, reverted, note = settleUpdate(dir, exe, version.Current); note != "" {
			log.Print(note)
		}
		if reverted {
			return errors.New("程序已经换回上一版，由系统重新启动")
		}
	}
	// While this process waited its turn, the enrolment may have been replaced
	// or removed.
	m, e := openMachine(dir)
	if errors.Is(e, errNotEnrolled) || errors.Is(e, errLoggedOut) {
		// Started by the system with nothing to run. The registration goes, so
		// that it is not started over and over.
		if platform.SystemScope() {
			// The machine's service is not this process's to remove. It ends
			// with the status its service manager does not answer by starting
			// it again.
			log.Print("这台机器还没有登录，后台服务没有可以运行的，先停下。管理员运行 whale login 之后它会自己启动")
			return exit.SaidAs(exit.Idle)
		}
		if errors.Is(e, errLoggedOut) {
			log.Print("这台电脑已经退出登录，后台服务自行移除。运行 whale login 重新登录")
		} else {
			log.Print("这台电脑没有登录，后台服务自行移除。需要时运行 whale login")
		}
		if b, e := platform.NewBackground(); e == nil {
			_, _ = b.Remove(true)
		}
		return nil
	}
	if e != nil {
		return e
	}
	// A computer that was enrolled by whale 0.3 gets its state in the layout
	// of today. What 0.3 kept stays where it is, for the day somebody puts
	// that version back.
	if m.state.legacy {
		if e = amend(dir, func(*localState) (bool, error) { return true, nil }); e != nil {
			return e
		}
		log.Print("已把 0.3 留下的登记换成新的格式（", stateName, "）。原来的 join.json 和 bridge.yaml 没有改动")
		if m.state.remark != "" {
			log.Print(m.state.remark)
		}
		if m, e = openMachine(dir); e != nil {
			return e
		}
	}
	if keys := m.state.unknown(); len(keys) > 0 {
		log.Print(stateName, " 里有这个版本不认识的设置，原样保留、不起作用：", platform.Plain(strings.Join(keys, "、")))
	}
	// The keeper comes first and the tunnels second: a computer whose
	// certificate has run out has things to see to before it can have any.
	k := newKeeper(m, true, exe, brewed)
	k.pending = proving
	journal := tunnel.NewJournal()
	defer func() { k.fleet.close() }()
	defer k.power(true)
	// What the keeper starts beside the loop ends with the loop.
	work, cancel := context.WithCancel(ctx)
	broken := false // this start ends because the program cannot run this computer
	defer func() {
		cancel()
		k.finish()
		// A start that was ended from outside says nothing about a new version.
		if k.pending && k.failed == "" && !broken {
			uncountStart(dir)
		}
	}()
	seen := stateDigest(dir)
	// begin connects the device with what is on disk. What it offers follows
	// as soon as the hub has been asked what it has of it.
	begin := func() error {
		for _, path := range sweep(dir, exe, brewed, staleAfter) {
			log.Print("清理了上次中断时留下的 ", path)
		}
		f, e := newFleet(m, journal)
		if e != nil {
			broken = true
			return e
		}
		k.fleet = f
		k.power(m.state.AllowSleep)
		log.Printf("%s 已启动：%s，%d 个服务", version.Banner(), platform.Plain(m.state.Device.Name), len(m.state.Services))
		for _, note := range f.apply(m.state.Services, k.halted) {
			log.Print(note)
		}
		return nil
	}
	// A computer that was switched off, or cut off, for longer than its
	// certificate lasts cannot start with it: the relay turns it away. The hub
	// still knows the key and signs a new certificate for it. Until it has,
	// the service stays here without a tunnel and keeps asking: ending would
	// only have the system start it again every few seconds, with nothing
	// changed. A certificate with time left is not looked at here, and costs a
	// start nothing.
	if now := time.Now(); m.leaf.NotAfter.Sub(now) < renewForce {
		k.recertify(work, now)
	}
	switch now := time.Now(); {
	case ctx.Err() != nil:
		return nil
	case m.usable(now):
		if e = begin(); e != nil {
			return e
		}
	case now.Before(m.leaf.NotBefore):
		log.Printf("%s：这台电脑的证书从 %s 起才有效，系统时间多半不对。时间校准后自动接上，登记没有改动", version.Banner(), m.leaf.NotBefore.Local().Format("2006-01-02"))
	default:
		log.Printf("%s：这台电脑的证书已于 %s 过期，中继不会接纳它。向门户续期成功后自动接上，登记没有改动", version.Banner(), m.leaf.NotAfter.UTC().Format("2006-01-02"))
	}
	tick := time.NewTicker(loopEvery)
	defer tick.Stop()
	failed := false
	started := m.leaf
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-tick.C:
			// A later certificate for the same key, from this process or from a
			// command, is taken up: the engines are started again with it.
			m.reread()
			if k.fleet != nil && m.leaf != started && k.fleet.active() == 0 {
				k.fleet.close()
				k.fleet = nil
			}
			if k.fleet == nil && !k.out && m.usable(now) {
				if e := begin(); e != nil {
					return e
				}
				started = m.leaf
			}
			// What was changed on this computer since the last look.
			if sum := stateDigest(dir); sum != seen {
				s, e := readState(dir)
				switch {
				case errors.Is(e, errNotEnrolled):
					// Gone: the next look at the enrolment ends this process.
					k.look = now
				case e != nil && !failed:
					log.Print("状态文件没有通过校验，保留上一份：", e)
				case e == nil && (s.Device.ID != m.state.Device.ID || s.Hub != m.state.Hub):
					k.look = now
				case e == nil:
					if failed {
						log.Print("状态文件校验已恢复")
					}
					seen, m.state = sum, s
					if k.fleet != nil && k.fleet.relay != s.Relay {
						k.fleet.close()
						k.fleet = nil
						if m.usable(now) {
							if e := begin(); e != nil {
								return e
							}
						}
					}
					if k.fleet != nil {
						for _, note := range k.fleet.apply(s.Services, k.halted) {
							log.Print(note)
						}
					}
					if s.AllowSleep != k.sleep {
						if k.power(s.AllowSleep); s.AllowSleep {
							log.Print("已改为允许闲置睡眠，不再让这台电脑保持唤醒")
						} else {
							log.Print("已改为不闲置睡眠：接着电源时让这台电脑保持唤醒")
						}
					}
					// The hub is asked now: what was changed here was changed
					// there first.
					k.sync = now
				}
				failed = e != nil && !errors.Is(e, errNotEnrolled)
			}
			if k.tick(work, now) {
				if k.failed != "" {
					return errors.New(k.failed)
				}
				return nil
			}
			// What the hub has just said may have changed what is to be served,
			// and whale.yaml with it.
			if sum := stateDigest(dir); sum != seen {
				if s, e := readState(dir); e == nil && s.Device.ID == m.state.Device.ID && s.Hub == m.state.Hub {
					seen, m.state = sum, s
				}
			}
			if k.fleet != nil && k.dirty {
				for _, note := range k.fleet.apply(m.state.Services, k.halted) {
					log.Print(note)
				}
			}
			k.dirty = false
		}
	}
}
