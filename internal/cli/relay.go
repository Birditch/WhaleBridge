package cli

import (
	"context"
	"flag"
	"fmt"
	"os"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
)

type relaySeen struct {
	ID      string  `json:"id"`
	Address string  `json:"address"`
	Region  *string `json:"region"`
	Version string  `json:"version"`
	Since   string  `json:"since"`
	Default bool    `json:"default"`
}

func cmdRelayList(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("relay list", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale relay list -h")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	var out struct {
		Relays []relaySeen `json:"relays"`
	}
	if e = m.Call(ctx, "/api/v1/device/relays", nil, &out); e != nil {
		return e
	}
	if *asJSON {
		return emit(out)
	}
	for _, r := range out.Relays {
		region := "未标注地区"
		if r.Region != nil && *r.Region != "" {
			region = platform.Plain(*r.Region)
		}
		mark := ""
		if r.Address == m.State.Relay {
			mark = "  ← 这台设备在用"
		}
		fmt.Printf("%s  %s  %s  whale %s%s\n", r.ID, r.Address, region, platform.Plain(r.Version), mark)
	}
	return nil
}

func cmdRelayStatus(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("relay status", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale relay status -h")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	r := measureRelay(ctx, m)
	if *asJSON {
		if e = emit(r); e != nil {
			return e
		}
	} else {
		r.print(os.Stdout)
	}
	if !r.OK {
		if *asJSON {
			return exit.ErrSaid
		}
		return &agent.OfflineError{Text: r.Error}
	}
	return nil
}
