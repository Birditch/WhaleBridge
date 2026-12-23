package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// mergeMain joins the per-lane files of every experiment into one JSON document
// with a stable order and one run per line.
func mergeMain(args []string) {
	f := flag.NewFlagSet("merge", flag.ExitOnError)
	raw := f.String("raw", "raw", "directory with *.laneN.jsonl")
	dir := f.String("out", ".", "result directory")
	f.Parse(args)
	files, err := filepath.Glob(filepath.Join(*raw, "*.lane*.jsonl"))
	fatal(err)
	type row struct {
		block    int
		at, text string
	}
	rows := map[string][]row{}
	for _, name := range files {
		in, err := os.Open(name)
		fatal(err)
		sc := bufio.NewScanner(in)
		sc.Buffer(nil, 16<<20)
		for sc.Scan() {
			var r struct {
				Exp   string
				Block int
				At    string
			}
			fatal(json.Unmarshal(sc.Bytes(), &r))
			rows[r.Exp] = append(rows[r.Exp], row{r.Block, r.At, sc.Text()})
		}
		fatal(sc.Err())
		in.Close()
	}
	for exp, list := range rows {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].block != list[j].block {
				return list[i].block < list[j].block
			}
			return list[i].at < list[j].at
		})
		lines := make([]string, len(list))
		for i, r := range list {
			lines[i] = r.text
		}
		store(*dir, exp, exp, lines)
	}
}

// defaultResults is where the published results are, seen from this directory.
const defaultResults = "../../docs/results/v0.3.0/transport"

// partSize is the most one result file holds. The release takes no file above
// 1 MiB, and the longer experiments record more than that.
const partSize = 900 << 10

// store writes the runs of one experiment, one to a line, as stem.json, or as
// stem.1.json, stem.2.json and so on when they do not fit one file. Whatever
// an earlier run left under either name goes first.
func store(dir, stem, exp string, lines []string) {
	stale, _ := filepath.Glob(filepath.Join(dir, stem+".*.json"))
	for _, name := range append(stale, filepath.Join(dir, stem+".json")) {
		os.Remove(name)
	}
	var parts [][]string
	for size, i := partSize, 0; i < len(lines); i++ {
		if size+len(lines[i]) > partSize {
			parts, size = append(parts, nil), 0
		}
		parts[len(parts)-1] = append(parts[len(parts)-1], lines[i])
		size += len(lines[i]) + 2
	}
	for i, part := range parts {
		name := filepath.Join(dir, stem+".json")
		if len(parts) > 1 {
			name = filepath.Join(dir, fmt.Sprintf("%s.%d.json", stem, i+1))
		}
		body := fmt.Sprintf("{\"exp\":%q,\"runs\":[\n%s\n]}\n", exp, strings.Join(part, ",\n"))
		fatal(os.WriteFile(name, []byte(body), 0o644))
		fmt.Printf("%s: %d runs, %d KiB\n", name, len(part), len(body)>>10)
	}
}

// stored lists the files that hold a result, in order.
func stored(dir, stem string) (names []string) {
	if name := filepath.Join(dir, stem+".json"); exists(name) {
		return []string{name}
	}
	for i := 1; ; i++ {
		name := filepath.Join(dir, fmt.Sprintf("%s.%d.json", stem, i))
		if !exists(name) {
			return names
		}
		names = append(names, name)
	}
}

func exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

// repackMain rewrites the results of a directory in the layout store keeps:
// for results recorded before the size of a file was limited, and after the
// limit changes. The runs themselves are copied byte for byte.
func repackMain(args []string) {
	f := flag.NewFlagSet("repack", flag.ExitOnError)
	dir := f.String("dir", defaultResults, "result directory")
	f.Parse(args)
	files, err := filepath.Glob(filepath.Join(*dir, "*.json"))
	fatal(err)
	stems := []string{}
	for _, name := range files {
		stem := strings.TrimSuffix(filepath.Base(name), ".json")
		if i := strings.LastIndexByte(stem, '.'); i >= 0 && strings.Trim(stem[i+1:], "0123456789") == "" {
			stem = stem[:i]
		}
		if !slices.Contains(stems, stem) {
			stems = append(stems, stem)
		}
	}
	for _, stem := range stems {
		var exp string
		var lines []string
		for _, name := range stored(*dir, stem) {
			b, err := os.ReadFile(name)
			fatal(err)
			var doc struct {
				Exp  string
				Runs []json.RawMessage
			}
			fatal(json.Unmarshal(b, &doc))
			exp = doc.Exp
			for _, r := range doc.Runs {
				lines = append(lines, string(r))
			}
		}
		store(*dir, stem, exp, lines)
	}
}

func planMain(args []string) {
	f := flag.NewFlagSet("plan", flag.ExitOnError)
	exp := f.String("exp", "matrix", "experiment name")
	rounds := f.Int("rounds", 1, "repetitions")
	lanes := f.Int("lanes", 1, "number of container pairs")
	f.Parse(args)
	all, err := plan(*exp, *rounds)
	fatal(err)
	longest := 0
	for i := range *lanes {
		total := 0
		for _, s := range lane(all, i, *lanes) {
			total += s.WarmMS + s.DurMS + 1000 + s.Count*25
		}
		longest = max(longest, total/1000)
	}
	fmt.Printf("%s: %d runs, about %d min on %d lanes\n", *exp, len(all), longest/60+1, *lanes)
}

// runs is a selection of raw records.
type runs []Record

func loadRuns(dir, exp string) (all, failed runs) {
	for _, name := range stored(dir, exp) {
		b, err := os.ReadFile(name)
		fatal(err)
		var doc struct{ Runs runs }
		fatal(json.Unmarshal(b, &doc))
		for _, r := range doc.Runs {
			if r.Failed {
				failed = append(failed, r)
			} else {
				all = append(all, r)
			}
		}
	}
	return all, failed
}

func (r runs) where(keep func(Record) bool) (out runs) {
	for _, x := range r {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}

func (r runs) cell(net string, bulk int, carrier string) runs {
	return r.where(func(x Record) bool { return x.Net == net && x.Bulk == bulk && x.Carrier == carrier })
}

// names lists the values of a field in order of first appearance.
func (r runs) names(f func(Record) string) (out []string) {
	for _, x := range r {
		if v := f(x); !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (r runs) samples() []float64 {
	var h [][][2]float64
	for _, x := range r {
		h = append(h, x.Hist)
	}
	return expand(h...)
}

func (r runs) values(f func(Record) float64) (out []float64) {
	for _, x := range r {
		out = append(out, f(x))
	}
	return out
}

func num(v float64) string {
	switch {
	case v >= never:
		return "未恢复"
	case v >= 100:
		return fmt.Sprintf("%.0f", v)
	case v >= 10:
		return fmt.Sprintf("%.1f", v)
	default:
		return fmt.Sprintf("%.2f", v)
	}
}

func trio(v []float64, q ...float64) string {
	parts := make([]string, len(q))
	for i := range q {
		parts[i] = num(quantile(v, q[i]))
	}
	return strings.Join(parts, " / ")
}

func span(v []float64) string { return num(quantile(v, 0)) + "–" + num(quantile(v, 1)) }

type table struct {
	w    io.Writer
	cols int
}

func newTable(w io.Writer, head ...string) *table {
	fmt.Fprintf(w, "\n| %s |\n|---|%s\n", strings.Join(head, " | "), strings.Repeat("---:|", len(head)-1))
	return &table{w, len(head)}
}
func (t *table) row(cells ...string) { fmt.Fprintf(t.w, "| %s |\n", strings.Join(cells, " | ")) }

func reportMain(args []string) {
	f := flag.NewFlagSet("report", flag.ExitOnError)
	dir := f.String("dir", defaultResults, "result directory")
	f.Parse(args)
	w := os.Stdout
	reportSummary(w, *dir)
	reportPing(w, *dir)
	reportMatrix(w, *dir)
	reportSmall(w, *dir)
	reportCPU(w, *dir)
	reportQuality(w, *dir)
	reportCalibration(w, *dir)
}

// reportSummary collects the figures that matter for the decision, at 100 ms
// round trip time. Every cell also appears in one of the detailed tables.
func reportSummary(w io.Writer, dir string) {
	fmt.Fprintln(w, "\n## 摘要，RTT 100 ms")
	t := newTable(w, append([]string{"场景"}, mainCarriers...)...)
	line := func(title, exp string, cell func(all runs, carrier string) string) {
		all, _ := loadRuns(dir, exp)
		row := []string{title}
		for _, c := range mainCarriers {
			text := "–"
			if all.where(func(r Record) bool { return r.Carrier == c }) != nil {
				text = cell(all, c)
			}
			row = append(row, text)
		}
		t.row(row...)
	}
	latency := func(net string, bulk int, q ...float64) func(runs, string) string {
		return func(all runs, c string) string { return trio(all.cell(net, bulk, c).samples(), q...) }
	}
	line("8 条流打字，丢包 2%，P95 / P99 ms", "matrix", latency("rtt100-loss2", 0, .95, .99))
	line("只有 1 条流打字，丢包 2%，P95 / P99 ms", "solo", latency("rtt100-loss2", 0, .95, .99))
	line("打字 + 1 条下载，丢包 2%，P50 / P95 ms", "matrix", latency("rtt100-loss2", 1, .5, .95))
	line("打字 + 1 条下载，丢包 0，P50 / P95 ms", "matrix", latency("rtt100-loss0", 1, .5, .95))
	line("打字 + 1 条下载，10 Mbit/s，P50 / P95 ms", "matrix", latency("rtt100-10mbit", 1, .5, .95))
	line("在已有连接上新开一条流，丢包 2%，P50 / P95 ms", "open", func(all runs, c string) string {
		mode := map[string]string{"tcp": "tcp-warm", "yamux": "yamux-stream", "quic": "quic-stream"}[c]
		var v []float64
		for _, r := range all {
			if r.Net == "rtt100-loss2" && r.Open == mode {
				v = append(v, r.Took...)
			}
		}
		return trio(v, .5, .95)
	})
	line("断网 2–4 秒，恢复后首次应答 P50 / P95 ms", "blackhole", func(all runs, c string) string {
		var v []float64
		for _, r := range all.cell("rtt100-loss0", 0, c) {
			if r.CutMS != 3000 {
				v = append(v, r.Recovery[0].First...)
			}
		}
		return trio(v, .5, .95)
	})
	alive := func(r Record) string {
		n := 0
		for _, v := range r.Recovery[0].First {
			if v < never {
				n++
			}
		}
		return fmt.Sprintf("%d/%d", n, len(r.Recovery[0].First))
	}
	line("1 条底层连接中断，受影响的流", "flow", func(all runs, c string) string {
		hit := all.where(func(r Record) bool { return r.Carrier == c }).names(func(r Record) string {
			n := 0
			for _, s := range r.Recovery[0].Stall {
				if s > 1000 {
					n++
				}
			}
			return fmt.Sprintf("%d/%d", n, len(r.Recovery[0].Stall))
		})
		return strings.Join(hit, "，")
	})
	line("客户端公网地址改变后存活的流", "roam", func(all runs, c string) string {
		return strings.Join(all.where(func(r Record) bool { return r.Carrier == c && r.Roam == roamNAT }).names(alive), "，")
	})
	line("下载 1 GiB 的 CPU 秒，两端合计", "cpu", func(all runs, c string) string {
		return num(median(all.cell("rtt30-100mbit-gso", 1, c).values(cpuPerGiB)))
	})
}

func cpuPerGiB(r Record) float64 {
	return (r.Client.Usage.UserS + r.Client.Usage.SysS + r.Server.Usage.UserS + r.Server.Usage.SysS) / gib(r)
}

// gib is the amount of data downloaded inside the window.
func gib(r Record) float64 { return r.DownMbps * r.Seconds * 1e6 / 8 / (1 << 30) }

func netOrder(all runs) (out []string) {
	have := all.names(func(r Record) string { return r.Net })
	for _, n := range matrixNets() {
		if slices.Contains(have, n.Name) {
			out = append(out, n.Name)
		}
	}
	return out
}

func reportPing(w io.Writer, dir string) {
	b, err := os.ReadFile(filepath.Join(dir, "ping.json"))
	if err != nil {
		return
	}
	var doc struct{ Runs []PingCheck }
	fatal(json.Unmarshal(b, &doc))
	fmt.Fprintln(w, "\n## ping")
	t := newTable(w, "档位", "RTT 均值 ms", "min–max ms", "mdev ms", "往返丢包 实测 / 预期 %", "平均连续丢失包数")
	for _, n := range matrixNets() {
		for _, p := range doc.Runs {
			if p.Net.Name == n.Name {
				run := "–"
				if p.Loss > 0 {
					run = num(p.LossRun)
				}
				t.row(n.Name, num(p.Avg), num(p.Min)+"–"+num(p.Max), num(p.Mdev), fmt.Sprintf("%.2f / %.2f", p.Loss, p.Expect), run)
			}
		}
	}
}

func reportMatrix(w io.Writer, dir string) {
	all, _ := loadRuns(dir, "matrix")
	if all == nil {
		return
	}
	nets := netOrder(all)
	loads := []string{"无大流量", "1 条下载", "1 条下载 + 1 条上传"}
	for bulk, title := range loads {
		fmt.Fprintf(w, "\n## 矩阵：%s，P50 / P95 / P99 ms\n", title)
		t := newTable(w, append([]string{"档位"}, mainCarriers...)...)
		for _, n := range nets {
			row := []string{n}
			for _, c := range mainCarriers {
				row = append(row, trio(all.cell(n, bulk, c).samples(), .5, .95, .99))
			}
			t.row(row...)
		}
		fmt.Fprintf(w, "\n### 最大值，以及各轮 P95 的范围 ms（%s）\n", title)
		t = newTable(w, append([]string{"档位"}, mainCarriers...)...)
		for _, n := range nets {
			row := []string{n}
			for _, c := range mainCarriers {
				cell := all.cell(n, bulk, c)
				row = append(row, num(quantile(cell.samples(), 1))+"；"+span(cell.values(func(r Record) float64 { return r.Lat.P95 })))
			}
			t.row(row...)
		}
	}
	fmt.Fprintln(w, "\n## 有大流量时交互 P95 相对无大流量的倍数（1 条下载；括号内为下载 + 上传）")
	t := newTable(w, append([]string{"档位"}, mainCarriers...)...)
	for _, n := range nets {
		row := []string{n}
		for _, c := range mainCarriers {
			base := quantile(all.cell(n, 0, c).samples(), .95)
			row = append(row, fmt.Sprintf("%.1f×（%.1f×）", quantile(all.cell(n, 1, c).samples(), .95)/base, quantile(all.cell(n, 2, c).samples(), .95)/base))
		}
		t.row(row...)
	}
	fmt.Fprintln(w, "\n## 单条下载的有效吞吐 Mbit/s：各轮中位数（范围）")
	t = newTable(w, append([]string{"档位"}, mainCarriers...)...)
	for _, n := range nets {
		row := []string{n}
		for _, c := range mainCarriers {
			v := all.cell(n, 1, c).values(func(r Record) float64 { return r.DownMbps })
			row = append(row, num(median(v))+"（"+span(v)+"）")
		}
		t.row(row...)
	}
	fmt.Fprintln(w, "\n## 同种子配对：同一组条件下相对 tcp 更低的次数（P95；P99）")
	t = newTable(w, "负载", "丢包类型", "yamux", "yamux4", "quic")
	kinds := []struct {
		name string
		has  func(string) bool
	}{
		{"0%", func(n string) bool { return strings.HasSuffix(n, "loss0") }},
		{"0.5%", func(n string) bool { return strings.HasSuffix(n, "loss0.5") }},
		{"2%", func(n string) bool { return strings.HasSuffix(n, "loss2") }},
		{"突发 2%", func(n string) bool { return strings.HasSuffix(n, "burst2") }},
		{"10 Mbit/s", func(n string) bool { return strings.HasSuffix(n, "10mbit") }},
	}
	for bulk, title := range loads {
		for _, k := range kinds {
			row := []string{title, k.name}
			for _, c := range []string{"yamux", "yamux4", "quic"} {
				var n, p95, p99 int
				for _, a := range all.where(func(r Record) bool { return r.Bulk == bulk && r.Carrier == "tcp" && k.has(r.Net) }) {
					for _, b := range all {
						if b.Block == a.Block && b.Carrier == c {
							n++
							if b.Lat.P95 < a.Lat.P95 {
								p95++
							}
							if b.Lat.P99 < a.Lat.P99 {
								p99++
							}
						}
					}
				}
				row = append(row, fmt.Sprintf("%d/%d；%d/%d", p95, n, p99, n))
			}
			t.row(row...)
		}
	}
}

func reportSmall(w io.Writer, dir string) {
	if all, _ := loadRuns(dir, "open"); all != nil {
		for _, part := range []struct {
			title string
			modes []string
		}{
			{"在已有连接上新开一条流", []string{"tcp-warm", "yamux-stream", "quic-stream"}},
			{"从零建立连接并开流", []string{"tcp-full", "tcp-resume", "quic-full", "quic-resume", "quic-0rtt"}},
		} {
			fmt.Fprintf(w, "\n## %s，到收到第一个应答字节，P50 / P95 / P99 / 最大 ms\n", part.title)
			t := newTable(w, append([]string{"档位"}, part.modes...)...)
			for _, n := range netOrder(all) {
				row := []string{n}
				for _, m := range part.modes {
					var v []float64
					for _, r := range all {
						if r.Net == n && r.Open == m {
							v = append(v, r.Took...)
						}
					}
					row = append(row, trio(v, .5, .95, .99, 1))
				}
				t.row(row...)
			}
		}
		fmt.Fprintln(w, "\n### 每次建流的 CPU（毫秒，客户端 + 服务端）、样本数、恢复会话数、0-RTT 接受数")
		t := newTable(w, append([]string{"项目"}, openModes...)...)
		cpu, count := []string{"CPU ms"}, []string{"样本 / 恢复 / 0-RTT / 失败"}
		for _, m := range openModes {
			var v []float64
			n, resumed, early, bad := 0, 0, 0, 0
			for _, r := range all {
				if r.Open == m {
					v = append(v, 1000*(r.Client.Usage.UserS+r.Client.Usage.SysS+r.Server.Usage.UserS+r.Server.Usage.SysS)/float64(len(r.Took)))
					n, resumed, early, bad = n+len(r.Took), resumed+r.Resumed, early+r.Early, bad+len(r.Errors)
				}
			}
			cpu = append(cpu, num(median(v)))
			count = append(count, fmt.Sprintf("%d / %d / %d / %d", n, resumed, early, bad))
		}
		t.row(cpu...)
		t.row(count...)
	}
	if all, _ := loadRuns(dir, "solo"); all != nil {
		names := []string{"tcp", "yamux", "quic"}
		fmt.Fprintln(w, "\n## 只有 1 条交互流，无大流量，P50 / P95 / P99 / 最大 ms")
		t := newTable(w, append([]string{"档位"}, names...)...)
		for _, n := range netOrder(all) {
			row := []string{n}
			for _, c := range names {
				row = append(row, trio(all.cell(n, 0, c).samples(), .5, .95, .99, 1))
			}
			t.row(row...)
		}
	}
	if all, _ := loadRuns(dir, "fetch"); all != nil {
		for _, kb := range []int{64, 512} {
			part := all.where(func(r Record) bool { return r.FetchKB == kb })
			fmt.Fprintf(w, "\n## 每 1.5 秒一段 %d KiB 输出：取完耗时 P50 / P95 ms；同时进行的交互延迟 P50 / P95 / P99 ms\n", kb)
			t := newTable(w, append([]string{"档位"}, mainCarriers...)...)
			for _, n := range netOrder(part) {
				row := []string{n}
				for _, c := range mainCarriers {
					var v []float64
					cell := part.cell(n, 0, c)
					for _, r := range cell {
						v = append(v, r.Fetch...)
					}
					row = append(row, trio(v, .5, .95)+"；"+trio(cell.samples(), .5, .95, .99))
				}
				t.row(row...)
			}
		}
	}
	if all, _ := loadRuns(dir, "blackhole"); all != nil {
		for _, l := range []struct {
			title string
			is    func(Record) bool
		}{
			{"恰好 3 秒", func(r Record) bool { return r.CutMS == 3000 }},
			{"2–4 秒随机", func(r Record) bool { return r.CutMS != 3000 }},
		} {
			blackhole(w, all.where(l.is), l.title)
		}
	}
	if all, _ := loadRuns(dir, "flow"); all != nil {
		fmt.Fprintln(w, "\n## 只有承载第 1 条流的底层连接中断 3 秒")
		t := newTable(w, "承载", "停顿超过 1 秒的流 / 总流数（各轮）", "受影响流的最长停顿 ms", "其余流的最长停顿 ms")
		for _, c := range mainCarriers {
			var hit []string
			var in, out []float64
			for _, r := range all.where(func(r Record) bool { return r.Carrier == c }) {
				n := 0
				for _, s := range r.Recovery[0].Stall {
					if s > 1000 {
						n++
						in = append(in, s)
					} else {
						out = append(out, s)
					}
				}
				hit = append(hit, fmt.Sprintf("%d/%d", n, len(r.Recovery[0].Stall)))
			}
			rest := "–"
			if len(out) > 0 {
				rest = num(quantile(out, 1))
			}
			t.row(c, strings.Join(hit, "，"), span(in), rest)
		}
	}
	if all, _ := loadRuns(dir, "longcut"); all != nil {
		fmt.Fprintln(w, "\n## 断网 35–55 秒后，8 条业务流的存活与恢复")
		survival(w, all, []string{"tcp", "yamux", "quic", "quic-patient"}, []condition{
			{"停手，恢复后再输入", func(r Record) bool { return r.Quiet }},
			{"持续输入", func(r Record) bool { return !r.Quiet }},
		})
	}
	if all, _ := loadRuns(dir, "roam"); all != nil {
		fmt.Fprintln(w, "\n## 断网 2–4 秒，同时客户端的网络发生变化")
		survival(w, all, []string{"tcp", "yamux", "quic", "quic-shielded"}, []condition{
			{"地址消失后原样恢复", func(r Record) bool { return r.Roam == roamSame }},
			{"地址消失后换成新地址", func(r Record) bool { return r.Roam == roamNew }},
			{"地址直接改变，本机无感知", func(r Record) bool { return r.Roam == roamNAT }},
		})
	}
	if all, _ := loadRuns(dir, "flap"); all != nil {
		fmt.Fprintln(w, "\n## 平均每 4 秒一次、每次 200 ms 的双向中断，P50 / P95 / P99 / 最大 ms")
		t := newTable(w, append([]string{"RTT ms", "大流量"}, mainCarriers...)...)
		for _, n := range netOrder(all) {
			for bulk := range 2 {
				row := []string{strings.TrimSuffix(strings.TrimPrefix(n, "rtt"), "-loss0"), []string{"无", "1 条下载"}[bulk]}
				for _, c := range mainCarriers {
					row = append(row, trio(all.cell(n, bulk, c).samples(), .5, .95, .99, 1))
				}
				t.row(row...)
			}
		}
	}
	if all, _ := loadRuns(dir, "ablation"); all != nil {
		names := []string{"tcp", "tcp-reno", "yamux", "yamux-4m", "yamux-tuned", "smux-32k", "smux-4k", "quic"}
		fmt.Fprintln(w, "\n## 变体（ablation）：1 条下载时的交互延迟 P50 / P95 / P99 ms，以及下载吞吐中位数 Mbit/s")
		t := newTable(w, append([]string{"档位"}, names...)...)
		for _, n := range netOrder(all) {
			row, rate := []string{n}, []string{"↳ Mbit/s"}
			for _, c := range names {
				cell := all.cell(n, 1, c)
				row = append(row, trio(cell.samples(), .5, .95, .99))
				rate = append(rate, num(median(cell.values(func(r Record) float64 { return r.DownMbps }))))
			}
			t.row(row...)
			t.row(rate...)
		}
		quiet := []string{"tcp", "yamux", "smux-4k", "quic"}
		fmt.Fprintln(w, "\n### 同一组变体，无大流量，P50 / P95 / P99 ms")
		t = newTable(w, append([]string{"档位"}, quiet...)...)
		for _, n := range netOrder(all.where(func(r Record) bool { return r.Bulk == 0 })) {
			row := []string{n}
			for _, c := range quiet {
				row = append(row, trio(all.cell(n, 0, c).samples(), .5, .95, .99))
			}
			t.row(row...)
		}
	}
}

// blackhole shows how long every stream, all of its backlog and the download
// need after the path is back.
func blackhole(w io.Writer, all runs, title string) {
	names := []string{"tcp", "tcp-thin", "tcp-thin-relay", "yamux", "yamux4", "quic"}
	parts := []struct {
		title string
		bulks int
		pick  func(Recovery) []float64
	}{
		{"各流第一次收到应答", 0, func(r Recovery) []float64 { return r.First }},
		{"积压消息全部得到应答", 0, func(r Recovery) []float64 { return r.Caught }},
		{"下载重新有数据到达", 1, func(r Recovery) []float64 { return []float64{*r.Bulk} }},
	}
	for _, p := range parts {
		fmt.Fprintf(w, "\n## 双向黑洞 %s，结束后到%s的时间，P50 / P95 / 最大 ms\n", title, p.title)
		t := newTable(w, append([]string{"RTT ms", "大流量"}, names...)...)
		for _, n := range netOrder(all) {
			for bulk := p.bulks; bulk < 2; bulk++ {
				row := []string{strings.TrimSuffix(strings.TrimPrefix(n, "rtt"), "-loss0"), []string{"无", "1 条下载"}[bulk]}
				for _, c := range names {
					var v []float64
					for _, r := range all.cell(n, bulk, c) {
						for _, x := range r.Recovery {
							v = append(v, p.pick(x)...)
						}
					}
					row = append(row, trio(v, .5, .95, 1))
				}
				t.row(row...)
			}
		}
	}
}

type condition struct {
	name string
	is   func(Record) bool
}

// survival shows how many streams were answered again after an outage and how
// long that took.
func survival(w io.Writer, all runs, names []string, conditions []condition) {
	t := newTable(w, "条件", "承载", "存活流 / 总流数（各轮）", "存活流恢复耗时 P50 / P95 / 最大 ms", "会话错误")
	for _, k := range conditions {
		for _, c := range names {
			var alive, problems []string
			var took []float64
			for _, r := range all.where(func(r Record) bool { return r.Carrier == c && k.is(r) }) {
				n := 0
				for _, v := range r.Recovery[0].First {
					if v < never {
						n++
						took = append(took, v)
					}
				}
				alive = append(alive, fmt.Sprintf("%d/%d", n, len(r.Recovery[0].First)))
				for _, e := range r.Errors {
					// Only the reason, without the stream or the socket addresses.
					e = strings.TrimSpace(e[strings.LastIndex(e, ": ")+1:])
					if !slices.Contains(problems, e) {
						problems = append(problems, e)
					}
				}
			}
			if len(took) == 0 {
				took = []float64{never}
			}
			t.row(k.name, c, strings.Join(alive, "，"), trio(took, .5, .95, 1), strings.Join(problems, "；"))
		}
	}
}

func reportCPU(w io.Writer, dir string) {
	if all, _ := loadRuns(dir, "cpu"); all != nil {
		fmt.Fprintln(w, "\n## 单条下载的 CPU 成本，各轮中位数（范围）")
		t := newTable(w, "网络", "承载", "吞吐 Mbit/s", "两端进程 CPU 秒 / GiB", "其中用户态 / 内核态", "接收端 / 发送端", "RSS 接收 / 发送 MiB", "内核套接字内存 接收 / 发送 KiB")
		for _, n := range all.names(func(r Record) string { return r.Net }) {
			for _, c := range []string{"tcp", "yamux", "quic"} {
				cell := all.cell(n, 1, c)
				if len(cell) == 0 {
					continue
				}
				per := func(f func(Record) float64) []float64 {
					return cell.values(func(r Record) float64 { return f(r) / gib(r) })
				}
				mid := func(f func(Record) float64) string { return num(median(cell.values(f))) }
				both := cell.values(cpuPerGiB)
				t.row(n, c, mid(func(r Record) float64 { return r.DownMbps }), num(median(both))+"（"+span(both)+"）",
					num(median(per(func(r Record) float64 { return r.Client.Usage.UserS + r.Server.Usage.UserS })))+" / "+num(median(per(func(r Record) float64 { return r.Client.Usage.SysS + r.Server.Usage.SysS }))),
					num(median(per(func(r Record) float64 { return r.Client.Usage.UserS + r.Client.Usage.SysS })))+" / "+num(median(per(func(r Record) float64 { return r.Server.Usage.UserS + r.Server.Usage.SysS }))),
					mid(func(r Record) float64 { return float64(r.Client.Usage.PeakKiB) / 1024 })+" / "+mid(func(r Record) float64 { return float64(r.Server.Usage.PeakKiB) / 1024 }),
					mid(func(r Record) float64 { return float64(r.Client.Usage.SockKiB) })+" / "+mid(func(r Record) float64 { return float64(r.Server.Usage.SockKiB) }))
			}
		}
		fmt.Fprintln(w, "\n## 8 条纯交互流的 CPU（每 1000 条往返消息的毫秒数，两端合计）")
		t = newTable(w, "承载", "中位数（范围）", "每条消息的线上报文数（两端合计）")
		for _, c := range []string{"tcp", "yamux", "quic"} {
			cell := all.where(func(r Record) bool { return r.Carrier == c && r.Streams == 8 })
			v := cell.values(func(r Record) float64 {
				return 1e6 * (r.Client.Usage.UserS + r.Client.Usage.SysS + r.Server.Usage.UserS + r.Server.Usage.SysS) / float64(r.Lat.N)
			})
			// Packets are counted from the start of the run, messages only in the window.
			p := cell.values(func(r Record) float64 {
				return float64(r.Client.Link.Packets+r.Server.Link.Packets) / (float64(r.Lat.N) * (r.Seconds + 3) / r.Seconds)
			})
			t.row(c, num(median(v))+"（"+span(v)+"）", num(median(p)))
		}
	}
	if all, _ := loadRuns(dir, "idle"); all != nil {
		fmt.Fprintln(w, "\n## 空闲流的内存：两端进程 RSS 之和 MiB（内核套接字内存 KiB）")
		counts := []int{0, 8, 64, 256}
		t := newTable(w, "承载", "0 条", "8 条", "64 条", "256 条", "每条流增量 KiB")
		for _, c := range []string{"tcp", "yamux", "quic"} {
			row := []string{c}
			var rss []float64
			for _, k := range counts {
				cell := all.where(func(r Record) bool { return r.Carrier == c && r.Streams == k })
				v := median(cell.values(func(r Record) float64 { return float64(r.Client.Usage.RSSKiB + r.Server.Usage.RSSKiB) }))
				s := median(cell.values(func(r Record) float64 { return float64(r.Client.Usage.SockKiB + r.Server.Usage.SockKiB) }))
				rss = append(rss, v)
				row = append(row, fmt.Sprintf("%s（%.0f）", num(v/1024), s))
			}
			row = append(row, num((rss[3]-rss[1])/float64(counts[3]-counts[1])))
			t.row(row...)
		}
	}
}

func reportQuality(w io.Writer, dir string) {
	fmt.Fprintln(w, "\n## 数据质量")
	t := newTable(w, "实验", "成功运行", "失败运行", "带错误信息的运行", "交互样本", "未应答", "发送唤醒延迟 P99 的中位数 / 最大 ms", "整机忙核数 中位数 / 最大", "QUIC UDP 接收缓冲溢出")
	for _, exp := range []string{"open", "matrix", "solo", "ablation", "fetch", "blackhole", "longcut", "roam", "flap", "flow", "cpu", "idle"} {
		all, failed := loadRuns(dir, exp)
		if all == nil && failed == nil {
			continue
		}
		var n, lost, bad int
		var over int64
		var lag, load []float64
		for _, r := range all {
			if r.Lat != nil {
				n, lost = n+r.Lat.N, lost+r.Lat.Lost
				lag = append(lag, r.LagP99)
			}
			if r.BusyCores > 0 {
				load = append(load, r.BusyCores)
			}
			if len(r.Errors) > 0 {
				bad++
			}
			if r.Carrier == "quic" {
				over += r.Client.Counters["Udp.RcvbufErrors"] + r.Server.Counters["Udp.RcvbufErrors"]
			}
		}
		t.row(exp, fmt.Sprint(len(all)), fmt.Sprint(len(failed)), fmt.Sprint(bad), fmt.Sprint(n), fmt.Sprint(lost), trio(lag, .5, 1), trio(load, .5, 1), fmt.Sprint(over))
	}
}

// reportCalibration compares the same seeds on one and on twelve container
// pairs, which shows what running experiments in parallel costs.
func reportCalibration(w io.Writer, dir string) {
	one, _ := loadRuns(dir, "calibrate-lanes1")
	many, _ := loadRuns(dir, "calibrate-lanes12")
	if one == nil || many == nil {
		return
	}
	fmt.Fprintln(w, "\n## 校准：相同种子，1 对与 12 对容器同时运行，P50 / P95 / P99 ms")
	t := newTable(w, append([]string{"档位", "大流量", "容器对数"}, mainCarriers...)...)
	type cell struct {
		net  string
		bulk int
	}
	for _, x := range []cell{{"rtt30-loss0", 0}, {"rtt30-loss0", 1}, {"rtt100-loss2", 1}} {
		for i, set := range []runs{one, many} {
			row := []string{x.net, []string{"无", "1 条下载"}[x.bulk], []string{"1", "12"}[i]}
			for _, c := range mainCarriers {
				common := set.cell(x.net, x.bulk, c).where(func(a Record) bool {
					return slices.ContainsFunc(one, func(b Record) bool { return a.Block == b.Block && b.Carrier == c })
				})
				row = append(row, trio(common.samples(), .5, .95, .99))
			}
			t.row(row...)
		}
	}
}
