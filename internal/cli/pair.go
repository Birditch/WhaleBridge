package cli

import (
	"context"
	"errors"
	"flag"
	"strings"

	"whalebridge/internal/exit"
	"whalebridge/internal/orca"
	"whalebridge/internal/platform"
)

func cmdPair(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("pair", flag.ContinueOnError)
	mobile := f.Bool("mobile", false, "给手机生成二维码")
	if e := parse(f, args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return e
		}
		// An option this command does not have was most likely meant for
		// orca. Which ones orca has is not for this program to know: it only
		// says where they go.
		own, rest := []string{"whale", "pair"}, []string{"--"}
		for _, a := range args {
			switch a {
			case "-mobile", "--mobile":
				own = append(own, a)
			case "--":
			default:
				rest = append(rest, platform.Plain(a))
			}
		}
		return exit.Misuse("%v\n要传给 orca 的选项请写在 -- 之后：%s", e, strings.Join(append(own, rest...), " "))
	}
	return orca.Pair(ctx, *mobile, f.Args())
}
