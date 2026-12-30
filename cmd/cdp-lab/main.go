// Command cdp-lab runs a disposable test. The default uses only loopback.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"miniskydive-go/internal/cdplab"
)

func run() (err error) {
	visible := flag.Bool("visible", false, "open the isolated fixture for manual testing, with no automation")
	configured := flag.Bool("model", false, "use the configured model API on synthetic text only")
	flag.Parse()
	if *configured && *visible {
		return fmt.Errorf("-model and -visible cannot be combined")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if !*visible {
		var cancel context.CancelFunc
		budget := 45 * time.Second
		if *configured {
			budget = 4 * time.Minute
		}
		ctx, cancel = context.WithTimeout(ctx, budget)
		defer cancel()
	}
	lab, err := cdplab.Start(ctx, *visible)
	if err != nil {
		return err
	}
	defer func() {
		if e := lab.Close(); err == nil {
			err = e
		}
	}()
	if *configured {
		return lab.VerifyModel(ctx, os.Stdout)
	}
	if !*visible {
		return lab.Verify(ctx, os.Stdout)
	}
	fmt.Printf("本机 CDP 端口 %d\n请选择「%s」。页面仅供测试，勿登录或填写敏感信息。\n关闭测试 Chrome 或按 Ctrl+C 结束。\n", lab.Port, cdplab.Title)
	select {
	case <-lab.Done():
	case <-ctx.Done():
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("测试环境已关闭。")
}
