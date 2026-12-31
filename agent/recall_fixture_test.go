package agent

import (
	"context"
	"errors"
	"time"
)

// recallFixture implements the same ports as the LAN model and browser. It checks the
// post-action state and the recalled record rather than announcing success on a timer.
type recallFixture struct{ stage int }

func (d *recallFixture) Observe(ctx context.Context) (Frame, error) {
	f := Frame{Origin: "test", Title: "离线测试页"}
	switch d.stage {
	case 0:
		f.Status = "等待检查"
		f.Controls = []Control{{1, "button", "检查连接"}}
	case 1:
		f.Status = "已连接"
		f.Controls = []Control{{2, "button", "查看结果"}}
	case 2:
		f.Status = "检查通过"
	}
	f.Revision = f.Status
	return f, ctx.Err()
}

func (d *recallFixture) Execute(ctx context.Context, f Frame, a Action) error {
	if a.Op != "click" || a.Target != d.stage+1 || d.stage > 1 {
		return ErrSyntax
	}
	if err := sleep(ctx, 300*time.Millisecond); err != nil {
		return err
	}
	d.stage++
	return nil
}

func (d *recallFixture) Stream(ctx context.Context, s State, yield func(string) error) error {
	var chunks []string
	switch s.Page.Status {
	case "等待检查":
		chunks = []string{"say \"定位检查连接按钮\"\ncli", "ck 1\n"}
	case "已连接":
		chunks = []string{"say \"已连接，打开检查结果\"\n", "click 2\n"}
	case "检查通过":
		chunks = []string{"escalate \"比对连接状态与最终结果\"\n"}
	default:
		return errors.New("无法识别测试状态")
	}
	for _, chunk := range chunks {
		if err := sleep(ctx, 360*time.Millisecond); err != nil {
			return err
		}
		if err := yield(chunk); err != nil {
			return err
		}
	}
	return nil
}

func (d *recallFixture) Review(ctx context.Context, s State) (Decision, error) {
	if err := sleep(ctx, 400*time.Millisecond); err != nil {
		return Decision{}, err
	}
	if s.Page.Status != "检查通过" {
		return Decision{}, errors.New("未观察到检查通过")
	}
	if s.Retrieved == nil && s.Plan == "" {
		return Decision{Continue: true, Plan: "recall_history turns 1-2"}, nil
	}
	if len(s.Retrieved) != 2 || s.Retrieved[0].Frame.Status != "已连接" || s.Retrieved[1].Frame.Status != "检查通过" {
		return Decision{}, errors.New("未检索到前两步的状态")
	}
	return Decision{Complete: true, Plan: `say "检查通过"`}, nil
}
