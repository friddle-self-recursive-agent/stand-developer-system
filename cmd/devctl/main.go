// devctl —— stand-developer-system CLI binary：connectops-onedev 唯一调用面（cli 通道）。
//
// 用法：
//
//	devctl probe                                  # 通道可达性探测
//	devctl ops                                    # 列 op 集 + 通道决策表
//	devctl <op> '{"offset":0,"count":20}'         # 执行 op，params=JSON 字节（'-' 读 stdin）
//
// 本地执行时设置 ONEDEV_URL 和 ONEDEV_TOKEN。
// ONEDEV_CHANNEL 可选（默认 cli，http 走 STAND_ENDPOINT）。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	onedev "github.com/friddle-self-recursive-agent/stand-developer-system/connectors/onedev"
)

func newCtx() context.Context { return context.Background() }

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "devctl:", err)
		os.Exit(1)
	}
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	switch args[0] {
	case "probe":
		must(onedev.Probe(newCtx()))
		fmt.Println(`{"probe":"ok"}`)
		return
	case "ops":
		out, _ := json.MarshalIndent(map[string]any{
			"type": onedev.Type(), "version": onedev.Version, "ops": onedev.Ops(),
			"decisionTable": onedev.DecisionTable(),
		}, "", "  ")
		fmt.Println(string(out))
		return
	case "-h", "--help", "help":
		usage()
		return
	}
	op := args[0]
	var params []byte
	if len(args) > 1 {
		if args[1] == "-" {
			b, err := io.ReadAll(os.Stdin)
			must(err)
			params = b
		} else {
			params = []byte(args[1])
		}
	}
	out, err := onedev.Invoke(newCtx(), op, params)
	if err != nil {
		fmt.Fprintln(os.Stderr, "devctl:", err)
		os.Exit(1)
	}
	fmt.Println(string(out))
}

func usage() {
	fmt.Fprintln(os.Stderr, `用法:
  devctl probe
  devctl ops
  devctl <op> [params JSON|-]
ops: onedev-project-list|onedev-project-get|onedev-build-list|onedev-build-get|onedev-build-watch|onedev-commit|onedev-issue-create
local: ONEDEV_URL ONEDEV_TOKEN
remote: ONEDEV_CHANNEL=http STAND_ENDPOINT STAND_TOKEN_FILE [STAND_CA_FILE]`)
}
