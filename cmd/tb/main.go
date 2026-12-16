// tb は SRE 向けの CloudWatch Logs エラー抽出・集計 CLI (Toil Buster)。
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/y-maeda1116/toil-buster-cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:], cli.IO{Stdout: os.Stdout, Stderr: os.Stderr}, cli.DefaultDeps(os.Stdout))
	stop()
	os.Exit(code)
}
