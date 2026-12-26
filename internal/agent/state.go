package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

// What a computer that is signed in to a hub keeps on its own disk.
//
//	whale.yaml      who it is, which hub and relay it belongs to, and where
//	                each service it offers leads on this computer
//	identity.key    its private key, which never leaves it
//	identity.crt    the certificate the hub signed for that key
//	ca.crt          what vouches for the relay
//	issuer.crt      what signed identity.crt
//
// The hub decides what a service is called, how it is reached and who may
// reach it. Where it leads is decided here and is told to nobody: the target
// of a service is in whale.yaml and nowhere else.

// StateSchema is the layout of whale.yaml this program reads and writes. A
// file of a later layout is left alone, and the person is told to update.
const StateSchema = 2

const StateName = "whale.yaml"

// LocalService is one service this computer offers, as far as this computer
// is concerned.
type LocalService struct {
	ID       string `yaml:"id"`
	Name     string `yaml:"name,omitempty"`  // as the hub last called it; the hub's word counts
	Proto    string `yaml:"proto,omitempty"` // as the hub last had it
	Target   string `yaml:"target,omitempty"`
	Template string `yaml:"template,omitempty"`
	Pool     int    `yaml:"pool,omitempty"`      // connections kept ready at the relay, 0 for the default
	LAN      bool   `yaml:"allow_lan,omitempty"` // the target may lie in the private network instead of on this computer
	// What a later version wrote and this one does not know is kept as it is.
	Extra map[string]any `yaml:",inline"`
}

// Carries is what the engine of a service has to be told about what travels
// in it: "udp" for datagrams, nothing for a stream of any kind.
func (s LocalService) Carries() string {
	if s.Proto == "udp" {
		return "udp"
	}
	return ""
}

func (s LocalService) Scope() int {
	if s.LAN {
		return tunnel.ScopeLAN
	}
	return tunnel.ScopeLoop
}

type LocalDevice struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
}

// LocalState is whale.yaml.
type LocalState struct {
	Schema     int            `yaml:"schema"`
	Hub        string         `yaml:"hub"`
	Relay      string         `yaml:"relay"`
	Device     LocalDevice    `yaml:"device"`
	Account    string         `yaml:"account,omitempty"`
	Pool       int            `yaml:"pool,omitempty"` // how many ready connections the relay keeps for one service
	At         time.Time      `yaml:"at"`
	Update     string         `yaml:"update,omitempty"` // "off" keeps the program from updating itself
	AllowSleep bool           `yaml:"allow_sleep,omitempty"`
	Direct     string         `yaml:"direct,omitempty"` // "off" keeps this computer from connecting to others without the relay in between
	Services   []LocalService `yaml:"services,omitempty"`
	Extra      map[string]any `yaml:",inline"`

	Legacy bool   `json:"-" yaml:"-"` // read from the files of 0.3; whale.yaml has not been written yet
	Remark string `json:"-" yaml:"-"` // what was left out while reading those files, for the log
}

var (
	ErrNotEnrolled = errors.New("这台电脑还没有登录。请先运行 whale login")
	ErrLoggedOut   = errors.New("这台电脑已经退出登录。运行 whale login 重新登录，原来的服务设置都还在")
	errBrokenState = errors.New("本机的登记文件已经损坏。请运行 whale uninstall 清理，再运行 whale login")
)

// NewerState is a whale.yaml that a later version of this program wrote.
type NewerState struct{ Schema int }

func (e *NewerState) Error() string {
	return fmt.Sprintf("本机的状态文件是更新版本的 whale 写的（schema %d），这个版本（%s）只认识到 schema %d，不会改动它。请把 whale 升级到写它的那个版本或更新的版本", e.Schema, version.Current, StateSchema)
}

// check reports what keeps a state from being used.
func (s *LocalState) check() error {
	switch {
	case s.Schema > StateSchema:
		return &NewerState{s.Schema}
	case s.Schema != StateSchema || !tunnel.ValidID.MatchString(s.Device.ID) || !tunnel.Addr(s.Relay, false) || s.Pool < 0 || s.Pool > 4096:
		return errBrokenState
	}
	if _, e := NewPortal(s.Hub); e != nil {
		return errBrokenState
	}
	seen := map[string]bool{}
	for i := range s.Services {
		v := &s.Services[i]
		if !tunnel.ValidID.MatchString(v.ID) || seen[v.ID] || v.Pool < 0 || v.Pool > 64 {
			return errBrokenState
		}
		seen[v.ID] = true
		if v.Target != "" {
			if e := tunnel.Permitted(v.Target, v.Scope()); e != nil {
				return fmt.Errorf("%s 里服务 %s 的目标 %s 不能用：%w", StateName, platform.Plain(v.Name), platform.Plain(v.Target), e)
			}
		}
	}
	return nil
}

// Unknown lists the settings in the file that this version does not know.
// They are kept when the file is written again, and they are said.
func (s *LocalState) Unknown() (keys []string) {
	keys = slices.Sorted(maps.Keys(s.Extra))
	for _, v := range s.Services {
		for _, k := range slices.Sorted(maps.Keys(v.Extra)) {
			if !slices.Contains(keys, "services."+k) {
				keys = append(keys, "services."+k)
			}
		}
	}
	return keys
}

// Find returns the service with the given id, or the one of that name.
func (s *LocalState) Find(ref string) *LocalService {
	for i := range s.Services {
		if s.Services[i].ID == ref {
			return &s.Services[i]
		}
	}
	for i := range s.Services {
		if s.Services[i].Name == ref {
			return &s.Services[i]
		}
	}
	return nil
}

// ReadState reads what this computer is signed in as. Where only the files of
// 0.3 are there, they are read as what they amount to today and nothing is
// written: a program that is being tried out before an update, or that will
// be put back afterwards, must leave them as they are.
func ReadState(dir string) (*LocalState, error) {
	raw, e := platform.ReadFile(filepath.Join(dir, StateName))
	if errors.Is(e, os.ErrNotExist) {
		return fromV1(dir)
	}
	if e != nil || len(raw) > 1<<20 {
		return nil, errBrokenState
	}
	s := &LocalState{}
	if yaml.Unmarshal(raw, s) != nil {
		// A later layout may have another shape altogether. That is no damage.
		if s.Schema > StateSchema {
			return nil, &NewerState{s.Schema}
		}
		return nil, errBrokenState
	}
	if e = s.check(); e != nil {
		return nil, e
	}
	return s, nil
}

// fromV1 reads the two files whale 0.3 kept: join.json, which said who the
// computer was, and bridge.yaml, which carried its one tunnel.
func fromV1(dir string) (*LocalState, error) {
	raw, e := platform.ReadFile(filepath.Join(dir, "join.json"))
	if errors.Is(e, os.ErrNotExist) {
		return nil, ErrNotEnrolled
	}
	var note Joined
	if e != nil || json.Unmarshal(raw, &note) != nil || note.Role != "device" || !tunnel.ValidID.MatchString(note.Identity) {
		return nil, errBrokenState
	}
	c := tunnel.Defaults()
	if raw, e = platform.ReadFile(filepath.Join(dir, "bridge.yaml")); e != nil || yaml.Unmarshal(raw, &c) != nil || len(c.Routes) != 1 {
		return nil, errBrokenState
	}
	s := &LocalState{Schema: StateSchema, Hub: note.Hub, Relay: c.Server, Device: LocalDevice{ID: note.Identity, Name: note.Name},
		Pool: c.Pool, At: note.At, Update: note.Update, AllowSleep: c.AllowSleep, Legacy: true}
	// 0.3 carried one thing, and it was Orca.
	v := LocalService{ID: c.Routes[0].Name, Name: "orca", Proto: "ws", Target: c.Routes[0].Target, Template: "orca"}
	if tunnel.Permitted(v.Target, tunnel.ScopeLoop) != nil {
		if v.LAN = true; tunnel.Permitted(v.Target, tunnel.ScopeLAN) != nil {
			s.Remark = "0.3 时设置的目标 " + platform.Plain(v.Target) + " 既不在本机也不在私有网段，这个版本不再接出这样的地址。请用 whale service update " + v.Name + " --target 重新指定"
			v.Target, v.LAN = "", false
		}
	}
	s.Services = []LocalService{v}
	if e = s.check(); e != nil {
		return nil, e
	}
	return s, nil
}

const stateHead = `# 鲸桥在这台电脑上的状态，由 whale 维护。可以看，改动请用 whale 的命令：
# 直接改这里的内容不会被门户知道。target 只保存在这台电脑上。
`

// Save writes whale.yaml in one step.
func (s *LocalState) Save(dir string) error {
	s.Schema = StateSchema
	text, e := yaml.Marshal(s)
	if e != nil {
		return e
	}
	if e = platform.WriteFile(filepath.Join(dir, StateName), append([]byte(stateHead), text...), 0600); e != nil {
		return errors.New("状态没能写入 " + dir + "，请检查这个目录的权限")
	}
	s.Legacy = false
	return nil
}

// amendWait is how long a command waits for another one that is changing the
// state at the same moment. Tests shorten it.
var amendWait = 5 * time.Second

// Amend changes whale.yaml. Whoever changes it reads it again first, under a
// lock, so that a command and the service never write over each other. change
// reports whether it altered anything.
func Amend(dir string, change func(*LocalState) (bool, error)) error {
	path := filepath.Join(dir, "state.lock")
	var release func()
	for end := time.Now().Add(amendWait); ; time.Sleep(50 * time.Millisecond) {
		r, ok, e := platform.Hold(path)
		if ok {
			release = r
			break
		}
		if e != nil || !time.Now().Before(end) {
			return errors.New("本机的状态正被另一条 whale 命令改动，请稍后重试")
		}
	}
	defer release()
	s, e := ReadState(dir)
	if e != nil {
		return e
	}
	was := s.Legacy
	changed, e := change(s)
	if e != nil || !changed && !was {
		return e
	}
	if e = s.check(); e != nil {
		return e
	}
	return s.Save(dir)
}
