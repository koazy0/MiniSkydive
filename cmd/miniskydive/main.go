// SPDX-License-Identifier: Apache-2.0
// Command miniskydive is a browser-only client for systems without Wails.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"
	"unicode"

	"miniskydive-go/internal/assistant"
	"miniskydive-go/internal/modelconfig"
)

// Model output and page labels must never send control sequences to the terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)
}

func run(ctx context.Context) error {
	port := flag.Int("port", 9222, "本机 Chrome 或 Edge 的 CDP 端口")
	vision := flag.Bool("vision", false, "向视觉模型发送选定标签页的可见区域截图")
	check := flag.Bool("check", false, "仅检查模型连接")
	flag.Parse()
	path, err := modelconfig.Path()
	if err != nil {
		return err
	}
	g, err := modelconfig.Gateway()
	if err != nil {
		return fmt.Errorf("请配置 %s · %w", path, err)
	}
	if *check {
		t, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		if err := g.Probe(t); err != nil {
			return err
		}
		fmt.Println("连接成功 ·", printable(g.Label))
		return nil
	}
	in, err := os.Stdin.Stat()
	if err != nil || in.Mode()&os.ModeCharDevice == 0 {
		return errors.New("需要交互终端逐步确认")
	}
	// One reader for the task, tab selection and action approvals.
	reader := bufio.NewScanner(os.Stdin)
	read := func(prompt string) string {
		fmt.Print(prompt)
		if !reader.Scan() {
			return ""
		}
		return strings.TrimSpace(reader.Text())
	}
	var s *assistant.Service
	s = assistant.WithWindow(func(u assistant.Update) {
		if u.Confirm != "" {
			fmt.Printf("\n%s\n", printable(u.Confirm))
			yes := read("允许本次操作？输入 yes 确认，其他输入取消 > ") == "yes"
			s.Answer(u.ID, u.Ticket, yes)
		} else if u.Step != "" {
			fmt.Println(printable(u.Step))
		}
	}, nil)
	defer s.ServiceShutdown()
	tabs, err := s.Tabs(ctx, *port)
	if err != nil {
		return err
	}
	if len(tabs) == 0 {
		return errors.New("未找到可操作的网页")
	}
	for i, tab := range tabs {
		fmt.Printf("%d  %s  %s\n", i+1, printable(tab.Origin), printable(tab.Title))
	}
	n, err := strconv.Atoi(read("选择标签页编号 > "))
	if err != nil || n < 1 || n > len(tabs) {
		return errors.New("未选择标签页")
	}
	goal := read("任务 > ")
	if goal == "" {
		return nil
	}
	reply, err := s.Submit(ctx, "cli", goal, *port, tabs[n-1], *vision, false, "text")
	if err != nil {
		return err
	}
	fmt.Println(printable(reply.Message))
	if reply.Summary != nil {
		fmt.Printf("按钮 %d · 输入框 %d · 链接 %d\n", reply.Summary.Buttons, reply.Summary.Inputs, reply.Summary.Links)
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	select {
	case <-ctx.Done():
		os.Exit(130)
	case err := <-done:
		if err != nil {
			fmt.Fprintln(os.Stderr, printable(err.Error()))
			os.Exit(1)
		}
	}
}
