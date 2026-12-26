package cli

import (
	"context"
	"errors"
	"flag"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/term"
)

func cmdUninstall(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	yes := f.Bool("yes", false, "不询问，直接卸载")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale uninstall -h")
	}
	if !*yes {
		if !agent.Interactive() {
			return exit.Misuse("卸载会把这台设备从账号里移除，它提供的服务和地址全部作废。确认要继续，请加 --yes")
		}
		if !confirm("这会把这台设备从账号里移除（它提供的服务和地址全部作废），并删除本程序的全部文件。继续吗？") {
			return errors.New("已取消，什么都没有改动")
		}
	}
	done, trouble, next := agent.Purge(ctx, false)
	for _, line := range done {
		say(term.Plain, "%s", line)
	}
	if len(done) == 0 && len(trouble) == 0 {
		say(term.OK, "这台电脑上没有需要清理的东西。")
	}
	for _, line := range trouble {
		say(term.Bad, "没有完成：%s", line)
	}
	for _, line := range next {
		say(term.Bold, "下一步：%s", line)
	}
	if len(trouble) > 0 {
		// Each line has said what is left. The command still did not do all it
		// was asked to.
		return exit.ErrSaid
	}
	return nil
}
