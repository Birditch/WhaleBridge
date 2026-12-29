package agent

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

	"whalebridge/internal/exit"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/logs"
	"whalebridge/internal/platform"
	"whalebridge/internal/power"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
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
	UpdateEvery  = 6 * time.Hour
	RemovedAsks  = 3                // how often in a row the hub has to say the computer was removed
	RemovedSpan  = 10 * time.Minute // and how far apart the first and the last of those have to be
)

// How often the hub is asked what it has of this device. Tests shorten them.
var (
	AskEvery    = 5 * time.Minute  // while the relay cannot be reached, or turns the device away: see askAgain
	HaltedEvery = time.Minute      // while something is halted there, or a service does not come up
	SyncEvery   = 15 * time.Minute // while all is well
	TroubleWait = 10 * time.Second // how long a service may take to come up, or the relay be out of reach, before the hub is asked about it
)

// PlaceRetry is how long the service waits before it gives the system
// another go at starting it, when the place of its state is missing.
var PlaceRetry = 30 * time.Second

// LoopEvery is how often the service looks around: at its configuration, at
// its program, at what is due. Tests shorten it.
var LoopEvery = 3 * time.Second

// renewRetry is how soon a renewal that failed is tried again once the
// certificate has run out, or is about to: the time doubles from here up to
// renewRetryMax. Tests shorten it.
var RenewRetry, RenewRetryMax = 5 * time.Second, 5 * time.Minute

type Keeper struct {
	Machine *Machine
	Fleet   *Fleet        // nil while this computer has no certificate the relay takes
	Carried *Carried      // what went over direct connections since the process started
	known   *hubapi.Facts // what the hub last said it knows of this computer
	post    post          // what the hub is told of how this service runs
	Exe     string
	brewed  bool
	Sleep   bool        // the configuration lets the computer sleep
	born    os.FileInfo // the program file as it was when this process started

	offline  time.Time         // since when the relay has not had this device
	patience time.Duration     // how long that may last before the hub is asked about it
	asked    time.Time         // when the hub was last asked
	sync     time.Time         // next time the hub is asked what it has of this device
	Halted   map[string]bool   // services the hub has halted: paused, or the allowance is used up
	dirty    bool              // the hub has just been heard: what is served is looked over again
	said     map[string]string // what was last written to the log about a service the hub halted
	dry      time.Time         // since when a service has had no connection ready at the relay
	lagging  time.Time         // since when a service has not come up
	out      bool              // the hub says this computer's key is no longer its device's
	Denied   int               // how often in a row it said the computer was removed
	deniedAt time.Time         // when it first said so
	Told     string            // what the hub last said that was worth a line in the log
	absent   time.Time         // since when the program file has been missing
	quiet    time.Time         // since when no stream has been active
	Wanted   time.Time         // since when a restart has been due
	Look     time.Time         // next look at the program file and the log
	Renewal  time.Time         // next attempt to renew the certificate
	Update   time.Time         // next look for a new version
	Vigil    power.Vigil       // what is asked of the system to keep the computer awake
	Moved    string            // the address the hub has moved to and was found at, until it is written down

	Job     chan string // set while a new version is being fetched beside the loop; its outcome arrives here
	Pending bool        // this process is a new version that has not reached the relay yet
	fine    time.Time   // since when the hub has said, every time it was asked, that nothing is wrong with this computer
	Failed  string      // why this start of a new version is given up

	Retry   time.Duration // how long the last renewal that failed is waited out before the next
	Refused string        // what stood in the way of that renewal, as it was last written to the log
}

func NewKeeper(m *Machine, sleep bool, exe string, brewed bool) *Keeper {
	k := &Keeper{Machine: m, Sleep: sleep, Exe: exe, brewed: brewed, Carried: NewCarried(), post: stationed(), Halted: map[string]bool{}, said: map[string]string{}, Vigil: power.Vigil{On: power.Mains}}
	k.born, _ = os.Stat(k.Exe)
	now := time.Now()
	k.Update = now.Add(2*time.Minute + time.Duration(rand.Int64N(int64(3*time.Minute))))
	k.Renewal = now.Add(time.Minute)
	return k
}

// Power follows what the configuration says about sleep, which may change
// while the service runs. On mains power the computer stays reachable, unless
// its owner allows it to sleep. On battery it sleeps as it always did, unless
// someone is connected and its lid is open: with the lid closed on battery
// nothing keeps it awake, whoever is connected. See package power.
func (k *Keeper) Power(allow bool) {
	k.Sleep = allow
	k.watch(time.Now(), false, false)
}

// watch has the vigil look at the computer's power and at who is connected,
// and writes down when the battery or the lid made it let go.
func (k *Keeper) watch(now time.Time, busy, idle bool) {
	if note := k.Vigil.Keep(now, k.Sleep, busy, idle); note != "" {
		log.Print(note)
	}
}

// recertify asks the hub for a new certificate and decides when it is asked
// again. While the certificate has weeks left, a failure waits for the next
// round, hours away. Once it is about to run out, or has, a failure that may
// pass by itself is tried again after seconds and then minutes, and one that
// somebody has to do something about every few minutes. The log gets a line
// when what stands in the way changes, not one for every try.
func (k *Keeper) recertify(ctx context.Context, now time.Time) (renewed bool) {
	pressing := k.Machine.Leaf.NotAfter.Sub(now) < renewForce
	e := k.Machine.Renew(ctx)
	switch {
	case e == nil:
		k.Renewal, k.Retry, k.Refused = now.Add(UpdateEvery), 0, ""
		log.Print("证书已续期，到期 ", k.Machine.Leaf.NotAfter.UTC().Format("2006-01-02"))
		return true
	case errors.Is(e, ErrStopped):
		return false
	}
	pause := UpdateEvery
	if pressing {
		switch ReasonOf(e) {
		case "device_removed", "device_revoked", "account_disabled", "unverified", "clock":
			pause, k.Retry = AskEvery, 0
		default:
			k.Retry = min(max(2*k.Retry, RenewRetry), RenewRetryMax)
			pause = k.Retry
		}
	}
	k.Renewal = now.Add(pause)
	if said := e.Error(); said != k.Refused {
		k.Refused = said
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
func (k *Keeper) missing() int {
	folder := func(path string) bool {
		st, e := os.Stat(path)
		return e == nil && st.IsDir()
	}
	if !k.brewed {
		if folder(filepath.Dir(k.Exe)) {
			return missingDeleted
		}
		return missingUnknown
	}
	prefix, formula, ok := platform.BrewPlace(k.Exe)
	if !ok || !folder(prefix) || platform.Exists(filepath.Join(prefix, "Cellar", formula)) || platform.Exists(filepath.Join(prefix, "opt", formula)) {
		return missingUnknown
	}
	return missingUninstalled
}

// current reports whether what is on disk is still the enrolment this process
// was started with: the same device of the same hub, with the same key. And
// whether that could be told at all.
func (k *Keeper) current() (same, sure bool) {
	s, e := ReadState(k.Machine.Dir)
	switch {
	case errors.Is(e, ErrNotEnrolled):
		return false, true
	case e != nil:
		return false, false
	case s.Device.ID != k.Machine.State.Device.ID || s.Hub != k.Machine.State.Hub:
		return false, true
	}
	der := pemBlock(k.Machine.Dir, "identity.crt")
	if der == nil {
		// Signed out: the key and the certificate went together.
		return false, !platform.Exists(filepath.Join(k.Machine.Dir, "identity.crt")) && !platform.Exists(filepath.Join(k.Machine.Dir, "identity.key"))
	}
	leaf, e := x509.ParseCertificate(der)
	if e != nil {
		return false, false
	}
	pub, ok := leaf.PublicKey.(ed25519.PublicKey)
	return ok && pub.Equal(k.Machine.Key.Public()), true
}

// explain writes one line when the hub starts saying something about this
// computer that its owner can act on.
func (k *Keeper) explain(e error) {
	why := ReasonOf(e)
	if why == k.Told {
		return
	}
	switch k.Told = why; why {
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
func (k *Keeper) automatic() bool {
	return !k.brewed && platform.Supervised() && k.Machine.State.Update != "off"
}

// reconcile brings this computer in step with what the hub has of it. A
// service the hub no longer has is no longer offered here and goes from
// whale.yaml; one it has halted, by its owner's pause or because the account's
// allowance is used up, is not kept connected until the hub says otherwise;
// and what the hub calls things is what they are called here. was is the
// state the hub was asked about: only what was in it is ever taken out, so
// that a service somebody added while the hub was being asked is not mistaken
// for one that was removed.
func (k *Keeper) reconcile(v *StatusSeen, was *LocalState) {
	remote := map[string]*ServiceSeen{}
	for i := range v.Device.Services {
		remote[v.Device.Services[i].ID] = &v.Device.Services[i]
	}
	var gone []string
	stale := v.Device.Name != "" && v.Device.Name != was.Device.Name || v.Account != "" && v.Account != was.Account ||
		v.Pool > 0 && v.Pool != was.Pool || tunnel.Addr(v.Relay, false) && v.Relay != was.Relay || k.Moved != ""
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
	k.Halted, k.dirty = halted, true
	if len(gone) == 0 && !stale {
		return
	}
	moved := false
	e := Amend(k.Machine.Dir, func(s *LocalState) (bool, error) {
		if s.Device.ID != was.Device.ID || s.Hub != was.Hub {
			return false, nil // a new enrolment: this answer is not about it
		}
		changed := false
		s.Services = slices.DeleteFunc(s.Services, func(l LocalService) bool {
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
		if k.Moved != "" && k.Moved != s.Hub {
			log.Printf("门户换了地址：%s（原来是 %s）。已经在新地址上核对过这台电脑，以后到那里去问", k.Moved, s.Hub)
			s.Hub, changed, moved = k.Moved, true, true
		}
		return changed, nil
	})
	if e != nil {
		log.Print("门户那边的变化没能记进本机的状态：", e)
	}
	// The enrolment is the same one, at the hub's new address: this process
	// goes on with it instead of starting over as for another hub.
	if at, bad := NewPortal(k.Moved); e == nil && moved && bad == nil {
		s := *k.Machine.State
		s.Hub = k.Moved
		k.Machine.Hub, k.Machine.State = at, &s
	}
	k.Moved = ""
}

// follows returns the address the hub says it has moved to, once this
// computer has been found there. An address where it is not found is not
// taken up, and the next round asks again.
func (k *Keeper) follows(ctx context.Context, address string) string {
	if address == "" || address == k.Machine.State.Hub {
		return ""
	}
	if !k.Machine.Reaches(ctx, address) {
		logs.Debugf("门户说它换到了 %s，但在那里没能核对这台电脑，暂时留在原来的地址", platform.Plain(address))
		return ""
	}
	return address
}

// Consult asks the hub what it has of this device and acts on the answer. It
// reports whether the hub vouched for the computer, and whether the process
// should end.
func (k *Keeper) Consult(ctx context.Context, now time.Time, online bool) (vouched, stop bool) {
	was := k.Machine.State
	report := hubapi.StatusReport{Direct: k.Carried.Report(k.Fleet), Facts: news(k.post.facts(was, Parked(k.Machine.Dir) == ParkedManual), k.known)}
	v, e := k.Machine.Report(ctx, report)
	// Does the hub explain why the relay does not have this device? An
	// account that is switched off, a device that is removed and a request
	// the hub would not check all do, and a hub that cannot be asked settles
	// nothing. Nor does anything need explaining while the certificate has
	// run out. Only when the hub knows the device and has nothing against it
	// is the relay's silence left for the program to answer for.
	switch {
	case e != nil || !k.Machine.Usable(now):
		k.fine = time.Time{}
	case k.fine.IsZero():
		k.fine = now
	}
	vouched = !k.fine.IsZero()
	switch {
	case e == nil:
		k.Carried.heard(report.Direct)
		k.known = v.Device.Facts
		k.Denied, k.deniedAt, k.out = 0, time.Time{}, false
		k.explain(nil)
		k.Moved = k.follows(ctx, v.Hub)
		k.reconcile(v, was)
		logs.Debugf("已向门户对账：账号里这台设备有 %d 个服务，本机在跑 %d 个，其中 %d 个被停用", len(v.Device.Services), len(k.Machine.State.Services), len(k.Halted))
		return vouched, false
	case Revoked(e):
		k.Denied, k.deniedAt = 0, time.Time{}
		if !k.out {
			k.out = true
			log.Print("门户说这台电脑的密钥已经不是它那台设备的了：在控制台里被退出登录，或被另一台电脑接替。设备和它的服务都还在账号里，运行 whale login 重新登录即可接上")
			k.Fleet.Close()
			k.Fleet = nil
		}
		return false, false
	case !Forgotten(e):
		k.Denied, k.deniedAt = 0, time.Time{}
		k.explain(e)
		return false, false
	}
	if k.Denied++; k.Denied == 1 {
		k.deniedAt = now
		log.Print("门户说这台电脑的登记已被移除。再确认几次，属实就清理本机的登记")
	}
	if k.Denied < RemovedAsks || now.Sub(k.deniedAt) < RemovedSpan {
		return false, false
	}
	// What is on disk may be a newer enrolment than the one this process was
	// started with. That one is not this process's to throw away.
	switch same, sure := k.current(); {
	case !sure:
		k.Denied, k.deniedAt = 0, time.Time{}
		return false, false
	case !same:
		log.Print("本机的登记已经换成新的，重新启动以换用")
	default:
		log.Print("门户确认这台电脑已经从账号里移除：删除本机的登记并停止后台服务。需要时重新运行 whale login")
		ClearState(k.Machine.Dir)
		if b, e := platform.NewBackground(); e == nil {
			_, _ = b.Remove(true)
		}
	}
	return false, true
}

// Tick does whatever is due and reports whether the process should end, to be
// started again by the system or because it has just removed itself.
func (k *Keeper) Tick(ctx context.Context, now time.Time) (stop bool) {
	busy := k.Fleet.active() > 0
	switch {
	case busy:
		k.quiet = time.Time{}
	case k.quiet.IsZero():
		k.quiet = now
	}
	idle := !k.quiet.IsZero() && now.Sub(k.quiet) >= idleBefore
	// Someone is working on this computer from afar: it does not doze off
	// under them, on battery either, as long as its lid is open.
	k.watch(now, busy, idle)
	// The hub is asked what it has of this device when the computer starts,
	// when something was changed here, every quarter of an hour, and sooner
	// when something is not as it should be: a service that does not come up
	// may have been paused or removed, and a relay that is out of reach may be
	// at another address by now, which only the hub can say: see relay.go. A
	// device the relay keeps turning away may also have been removed from its
	// owner's account. Only the hub saying so counts for that, and it has to
	// say so several times over ten minutes; then this computer stops trying
	// and forgets its enrolment. The program stays.
	online := k.Fleet.Online()
	switch {
	case online:
		k.offline, k.Denied, k.deniedAt, k.fine = time.Time{}, 0, time.Time{}, time.Time{}
	case k.offline.IsZero():
		k.offline, k.patience = now, patience()
	}
	// A connection from before outlives the address it was made to. A relay
	// that has this device and yet gets no new connection from it is out of
	// reach as well.
	switch {
	case !k.Fleet.Dry():
		k.dry = time.Time{}
	case k.dry.IsZero():
		k.dry = now
	}
	if late := len(k.Fleet.Lagging()) > 0 || !k.dry.IsZero() && now.Sub(k.dry) >= TroubleWait; !late {
		k.lagging = time.Time{}
	} else if k.lagging.IsZero() {
		k.lagging = now
		if soon := now.Add(TroubleWait); online && soon.Before(k.sync) {
			k.sync = soon
		}
	}
	vouched := false // the hub has just said that nothing is wrong with this computer
	due := !now.Before(k.sync)
	if !online && k.Fleet != nil {
		// Whenever the next question was meant to be asked, the first one after
		// the relay is lost does not wait for it.
		due = now.Sub(k.offline) >= k.patience && (due || k.asked.Before(k.offline))
	}
	if due {
		pause := SyncEvery
		switch {
		case !online:
			pause = askAgain(now.Sub(k.offline))
		case len(k.Halted) > 0 || !k.lagging.IsZero():
			pause = HaltedEvery
		}
		k.asked, k.sync = now, now.Add(pause)
		if vouched, stop = k.Consult(ctx, now, online); stop {
			return true
		}
		if len(k.Halted) > 0 && k.sync.After(now.Add(HaltedEvery)) {
			k.sync = now.Add(HaltedEvery)
		}
	}
	// A new version has proved itself once the relay has this device. One
	// that runs on without it gives this start up, but only when the hub says
	// that nothing is wrong with the computer, and has said so every time it
	// was asked for ten minutes: the next start counts again, and after the
	// last the old program is put back. Where the hub explains the relay's
	// silence, or cannot be asked, nothing is concluded however long that
	// lasts. The new version stays on trial until the device is let in again.
	if k.Pending {
		switch {
		case online:
			k.Pending = false
			if to := confirmUpdate(k.Machine.Dir, k.Exe); to != "" {
				log.Print("新版本 ", to, " 已经连上服务器，更新完成")
			}
		case vouched && now.Sub(k.fine) >= provingLimit:
			k.Failed = "更新后的程序一直连不上服务器，而门户这十分钟里每次都说这台电脑没有问题：结束这次启动"
			return true
		}
	}
	if !now.Before(k.Look) {
		k.Look = now.Add(20 * time.Second)
		trimLog(platform.LogPathFor(k.Machine.Dir))
		// Someone signed this computer in again, or out, while this process
		// was running: it starts over with what is on disk now. Where a
		// command only renewed the certificate, that one is taken up as it is.
		if same, sure := k.current(); sure && !same {
			log.Print("本机的登记有变化，重新启动以换用")
			return true
		}
		switch st, e := os.Stat(k.Exe); {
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
				Purge(ctx, true)
				return true
			case missingDeleted:
				log.Print("程序文件 ", k.Exe, " 不见了。这台电脑的登记和密钥都保留，后台服务停止并取消自动启动。重新安装后运行 whale start 即可恢复")
				if b, e := platform.NewBackground(); e == nil {
					_, _ = b.Remove(true)
				}
				return true
			}
		case e == nil:
			k.absent = time.Time{}
			if k.Wanted.IsZero() && k.born != nil && (!os.SameFile(st, k.born) || st.Size() != k.born.Size() || !st.ModTime().Equal(k.born.ModTime())) {
				k.Wanted = now
				log.Print("程序文件已更新，空闲时换用新版本")
			}
		}
	}
	if !k.Wanted.IsZero() && (idle || now.Sub(k.Wanted) >= restartLimit) {
		log.Print("重新启动以换用新版本")
		return true
	}
	if left := k.Machine.Leaf.NotAfter.Sub(now); !k.out && !now.Before(k.Renewal) && left < renewBefore && (idle || left < renewForce) {
		k.recertify(ctx, now)
	}
	// A new version is fetched and checked beside this loop: a download may
	// take minutes, and the loop is what notices everything else.
	if k.Job != nil {
		select {
		case line := <-k.Job:
			k.Job = nil
			if line != "" {
				log.Print(line)
			}
			k.Look = now
		default:
		}
	}
	if !now.Before(k.Update) && k.Job == nil {
		k.Update = now.Add(UpdateEvery + time.Duration(rand.Int64N(int64(time.Hour))))
		if k.automatic() && k.Wanted.IsZero() && !k.Pending {
			done, dir, exe := make(chan string, 1), k.Machine.Dir, k.Exe
			k.Job = done
			go func() { done <- Refresh(ctx, dir, exe) }()
		}
	}
	return false
}

// Farewell tells the hub, as the service ends, what went over direct
// connections since it was last asked. The next process counts from nothing,
// so what is not said now is never known. It is given a moment and no more:
// whoever stops the service is waiting.
func (k *Keeper) Farewell(ctx context.Context) {
	report := hubapi.StatusReport{Direct: k.Carried.Report(k.Fleet)}
	if k.out || !k.Carried.news(report.Direct) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), FarewellWait)
	defer cancel()
	if _, e := k.Machine.Report(ctx, report); e == nil {
		k.Carried.heard(report.Direct)
	}
}

// FarewellWait is how long the service waits, as it ends, for the hub to hear
// what it has last to say. Tests change it.
var FarewellWait = 3 * time.Second

// Finish waits a moment for a fetch that is still going on. Its context has
// ended by then, so it is on its way out.
func (k *Keeper) Finish() {
	if k.Job == nil {
		return
	}
	select {
	case <-k.Job:
	case <-time.After(5 * time.Second):
	}
	k.Job = nil
}

// LockRetry is how often a service that found another one at work looks
// whether it is its turn. Tests shorten it.
var LockRetry = 2 * time.Second

// Alone waits until this process is the only service of the computer
// enrolled in dir. Two sessions of one user may each start the service; the
// second does not give up, to be started again and again, but waits its
// turn.
func Alone(ctx context.Context, dir string) (release func(), err error) {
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
			return nil, ErrStopped
		case <-time.After(LockRetry):
		}
	}
}

// Working reports whether a service is at work for the computer enrolled in
// dir, whoever started it: somebody holds the lock a service keeps for as
// long as it runs. Asking takes the lock for an instant when nobody has it;
// a service that starts in that instant waits its turn and tries again.
func Working(dir string) bool {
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

// Daemon runs the service of this computer. With wait set it was started by
// a service manager that does not know whether anybody has signed in, see
// DaemonWaiting.
func Daemon(ctx context.Context, wait bool) error {
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	exe, brewed, e := platform.Program()
	if e != nil {
		return e
	}
	return platform.UnderManager(ctx, func(ctx context.Context) error {
		if wait {
			return DaemonWaiting(ctx, dir, exe, brewed)
		}
		return DaemonIn(ctx, dir, exe, brewed)
	})
}

// EnrolRetry is how often a service that was told to wait looks whether
// somebody has signed in. Tests shorten it.
var EnrolRetry = 5 * time.Second

// EnrolSettle is how long an enrolment that cannot be read is given to
// become one that can: whoever signs in writes several files, and a service
// that looks in between sees half of them. Tests shorten it.
var EnrolSettle = 3 * time.Second

// DaemonWaiting is DaemonIn for a service manager that starts the service
// whether or not anybody has signed in, and starts it again whenever it ends:
// Homebrew's, or one somebody set up themselves. With nothing to run, a
// service that ended would be started over and over, so this one stays, says
// once what it waits for, and begins as soon as the computer is signed in. It
// removes no registration either: the one it was started through is not this
// program's to remove.
//
// Once it has begun it ends like any other: for a new version of the
// program, or because the computer was signed out or in again. The service
// manager starts it again, and it waits again if that is what there is to do.
func DaemonWaiting(ctx context.Context, dir, exe string, brewed bool) error {
	var unread time.Time // since when what is on disk could not be read
	for said := false; ; {
		_, e := OpenMachine(dir)
		switch {
		case e == nil:
			return DaemonIn(ctx, dir, exe, brewed)
		case errors.Is(e, ErrNotEnrolled) || errors.Is(e, ErrLoggedOut):
			if unread = (time.Time{}); !said {
				said = true
				trimLog(platform.LogPathFor(dir))
				log.Print("这台电脑还没有登录，后台服务先等着。运行 whale login --no-service 之后它会自己接上，不需要重新启动")
			}
		case unread.IsZero():
			unread = time.Now()
		case time.Since(unread) >= EnrolSettle:
			// It stays that way. The service proper says what is wrong with it.
			return DaemonIn(ctx, dir, exe, brewed)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(EnrolRetry):
		}
	}
}

// stateDigest names what whale.yaml says right now, so that a change is
// noticed without reading into it.
func stateDigest(dir string) (sum [32]byte) {
	raw, e := platform.ReadFile(filepath.Join(dir, StateName))
	if e != nil {
		return sum
	}
	return sha256.Sum256(raw)
}

// DaemonIn runs the service of the computer signed in in dir, for the program
// at exe.
func DaemonIn(ctx context.Context, dir, exe string, brewed bool) error {
	// First of all, so that a service which ends at once, over and over, does
	// not fill the disk with what it says each time.
	trimLog(platform.LogPathFor(dir))
	enrolled := platform.Exists(filepath.Join(dir, StateName)) || platform.Exists(filepath.Join(dir, "join.json"))
	if !enrolled && !platform.Exists(filepath.Dir(dir)) {
		// The place the enrolment is kept in is not there at all: a disk that
		// is not mounted yet. Nothing is concluded from that.
		select {
		case <-ctx.Done():
		case <-time.After(PlaceRetry):
		}
		return fmt.Errorf("状态目录 %s 所在的位置不存在（磁盘可能还没有挂载），稍后重试", dir)
	}
	proving := false
	if enrolled {
		release, held := Alone(ctx, dir)
		if errors.Is(held, ErrStopped) {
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
		if proving, reverted, note = SettleUpdate(dir, exe, version.Current); note != "" {
			log.Print(note)
		}
		if reverted {
			return errors.New("程序已经换回上一版，由系统重新启动")
		}
	}
	// While this process waited its turn, the enrolment may have been replaced
	// or removed. What the file says is noted before it is read: a change in
	// between is then one the first look finds.
	seen := stateDigest(dir)
	m, e := OpenMachine(dir)
	if errors.Is(e, ErrNotEnrolled) || errors.Is(e, ErrLoggedOut) {
		// Started by the system with nothing to run. The registration goes, so
		// that it is not started over and over.
		if platform.SystemScope() {
			// The machine's service is not this process's to remove. It ends
			// with the status its service manager does not answer by starting
			// it again.
			log.Print("这台机器还没有登录，后台服务没有可以运行的，先停下。管理员运行 whale login 之后它会自己启动")
			return exit.SaidAs(exit.Idle)
		}
		if errors.Is(e, ErrLoggedOut) {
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
	if m.State.Legacy {
		if e = Amend(dir, func(*LocalState) (bool, error) { return true, nil }); e != nil {
			return e
		}
		log.Print("已把 0.3 留下的登记换成新的格式（", StateName, "）。原来的 join.json 和 bridge.yaml 没有改动")
		if m.State.Remark != "" {
			log.Print(m.State.Remark)
		}
		seen = stateDigest(dir)
		if m, e = OpenMachine(dir); e != nil {
			return e
		}
	}
	if keys := m.State.Unknown(); len(keys) > 0 {
		log.Print(StateName, " 里有这个版本不认识的设置，原样保留、不起作用：", platform.Plain(strings.Join(keys, "、")))
	}
	// The keeper comes first and the tunnels second: a computer whose
	// certificate has run out has things to see to before it can have any.
	k := NewKeeper(m, true, exe, brewed)
	k.Pending = proving
	journal := logs.NewJournal()
	defer func() {
		k.Fleet.Close()
		k.Farewell(ctx)
	}()
	defer k.Power(true)
	// What the keeper starts beside the loop ends with the loop.
	work, cancel := context.WithCancel(ctx)
	broken := false // this start ends because the program cannot run this computer
	defer func() {
		cancel()
		k.Finish()
		// A start that was ended from outside says nothing about a new version.
		if k.Pending && k.Failed == "" && !broken {
			UncountStart(dir)
		}
	}()
	// begin connects the device with what is on disk. What it offers follows
	// as soon as the hub has been asked what it has of it.
	begin := func() error {
		for _, path := range Sweep(dir, exe, brewed, StaleAfter) {
			log.Print("清理了上次中断时留下的 ", path)
		}
		f, e := NewFleet(m, journal)
		if e != nil {
			broken = true
			return e
		}
		k.Fleet, f.Carried = f, k.Carried
		k.Power(m.State.AllowSleep)
		log.Printf("%s 已启动：%s，%d 个服务", version.Banner(), platform.Plain(m.State.Device.Name), len(m.State.Services))
		for _, note := range f.Apply(m.State.Services, k.Halted) {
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
	if now := time.Now(); m.Leaf.NotAfter.Sub(now) < renewForce {
		k.recertify(work, now)
	}
	switch now := time.Now(); {
	case ctx.Err() != nil:
		return nil
	case m.Usable(now):
		if e = begin(); e != nil {
			return e
		}
	case now.Before(m.Leaf.NotBefore):
		log.Printf("%s：这台电脑的证书从 %s 起才有效，系统时间多半不对。时间校准后自动接上，登记没有改动", version.Banner(), m.Leaf.NotBefore.Local().Format("2006-01-02"))
	default:
		log.Printf("%s：这台电脑的证书已于 %s 过期，中继不会接纳它。向门户续期成功后自动接上，登记没有改动", version.Banner(), m.Leaf.NotAfter.UTC().Format("2006-01-02"))
	}
	failed := false // whale.yaml could not be read at the last look
	// follow takes up what was changed in whale.yaml since the last look, all of
	// it: whoever marks the file as seen has to act on everything it says.
	follow := func(now time.Time) error {
		sum := stateDigest(dir)
		if sum == seen {
			return nil
		}
		s, e := ReadState(dir)
		switch {
		case errors.Is(e, ErrNotEnrolled):
			// Gone: the next look at the enrolment ends this process.
			k.Look = now
		case e != nil && !failed:
			log.Print("状态文件没有通过校验，保留上一份：", e)
		case e == nil && (s.Device.ID != m.State.Device.ID || s.Hub != m.State.Hub):
			k.Look = now
		case e == nil:
			if failed {
				log.Print("状态文件校验已恢复")
			}
			seen, m.State = sum, s
			if k.Fleet != nil && k.Fleet.Relay != s.Relay {
				k.Fleet.Close()
				k.Fleet = nil
				if m.Usable(now) {
					if e := begin(); e != nil {
						return e
					}
				}
			}
			if k.Fleet != nil {
				for _, note := range k.Fleet.Apply(s.Services, k.Halted) {
					log.Print(note)
				}
			}
			if s.AllowSleep != k.Sleep {
				if k.Power(s.AllowSleep); s.AllowSleep {
					log.Print("已改为允许闲置睡眠，不再让这台电脑保持唤醒")
				} else {
					log.Print("已改为不闲置睡眠：接着电源时让这台电脑保持唤醒。用电池并且合上盖子时照常睡眠")
				}
			}
			// The hub is asked now: what was changed here was changed
			// there first.
			k.sync = now
		}
		failed = e != nil && !errors.Is(e, ErrNotEnrolled)
		return nil
	}
	tick := time.NewTicker(LoopEvery)
	defer tick.Stop()
	started := m.Leaf
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-tick.C:
			// A later certificate for the same key, from this process or from a
			// command, is taken up: the engines are started again with it.
			m.reread()
			if k.Fleet != nil && m.Leaf != started && k.Fleet.active() == 0 {
				k.Fleet.Close()
				k.Fleet = nil
			}
			if k.Fleet == nil && !k.out && m.Usable(now) {
				if e := begin(); e != nil {
					return e
				}
				started = m.Leaf
			}
			if e := follow(now); e != nil {
				return e
			}
			if k.Tick(work, now) {
				if k.Failed != "" {
					return errors.New(k.Failed)
				}
				return nil
			}
			// What the hub has just said may have changed what is to be served,
			// and whale.yaml with it. So may somebody on this computer, in the
			// time the hub took to answer.
			if e := follow(now); e != nil {
				return e
			}
			if k.Fleet != nil && k.dirty {
				for _, note := range k.Fleet.Apply(m.State.Services, k.Halted) {
					log.Print(note)
				}
			}
			k.dirty = false
		}
	}
}
