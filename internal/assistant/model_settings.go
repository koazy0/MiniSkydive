// SPDX-License-Identifier: Apache-2.0
package assistant

import (
	"context"
	"errors"
	"strings"
	"time"

	"miniskydive-go/internal/modelconfig"
	"miniskydive-go/model"
)

type modelState struct {
	path     string
	opt      model.Options
	loadErr  error
	revision int
}

// The view never returns a saved secret to the webview.
type ModelView struct {
	FastMaxTokens    int    `json:"fastMaxTokens"`
	ReflectMaxTokens int    `json:"reflectMaxTokens"`
	Protocol         string `json:"protocol"`
	BaseURL          string `json:"baseUrl"`
	Name             string `json:"name"`
	Reflect          string `json:"reflect"`
	Dialect          string `json:"dialect"`
	HasKey           bool   `json:"hasKey"`
	ConfigPath       string `json:"configPath"`
	Problem          string `json:"problem"`
	Revision         int    `json:"revision"`
}

type ModelEdit struct {
	FastMaxTokens    int    `json:"fastMaxTokens"`
	ReflectMaxTokens int    `json:"reflectMaxTokens"`
	Protocol         string `json:"protocol"`
	BaseURL          string `json:"baseUrl"`
	Name             string `json:"name"`
	Reflect          string `json:"reflect"`
	Dialect          string `json:"dialect"`
	Secret           string `json:"secret"`
	ClearKey         bool   `json:"clearKey"`
	Revision         int    `json:"revision"`
}

func (s *Service) loadModel() {
	st := &s.settings
	st.path, st.loadErr = modelconfig.Path()
	if st.loadErr != nil {
		return
	}
	st.opt, st.loadErr = modelconfig.Load(st.path)
	if st.loadErr != nil || st.opt.Name == "" {
		return
	}
	s.client, st.loadErr = model.Connect(st.opt)
	if s.client != nil {
		s.name = s.client.Label
	}
}

func (s *Service) ModelSettings() ModelView {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.settings
	o := st.opt
	o.ApplyTokenDefaults()
	v := ModelView{Protocol: string(o.Protocol), BaseURL: o.BaseURL, Name: o.Name, Reflect: o.Reflect, Dialect: o.Dialect, HasKey: o.Key != "", ConfigPath: st.path, Revision: st.revision}
	v.FastMaxTokens, v.ReflectMaxTokens = int(o.FastMaxTokens), int(o.ReflectMaxTokens)
	if st.loadErr != nil {
		v.Problem = st.loadErr.Error()
	}
	return v
}

func (st *modelState) resolve(input ModelEdit) (model.Options, error) {
	if st.revision != input.Revision {
		return model.Options{}, errors.New("配置已更新，请重新打开设置")
	}
	// Older callers omit these fields. Editing the endpoint must not reset
	// the token limits that were loaded from the user's YAML.
	if input.FastMaxTokens == 0 {
		input.FastMaxTokens = int(st.opt.FastMaxTokens)
	}
	if input.ReflectMaxTokens == 0 {
		input.ReflectMaxTokens = int(st.opt.ReflectMaxTokens)
	}
	o, e := modelconfig.Normalize(model.Options{
		Protocol: model.Protocol(input.Protocol), BaseURL: input.BaseURL, Name: input.Name,
		Reflect: input.Reflect, Dialect: input.Dialect, Key: input.Secret,
		FastMaxTokens: model.TokenLimit(input.FastMaxTokens), ReflectMaxTokens: model.TokenLimit(input.ReflectMaxTokens),
	})
	if e != nil {
		return o, e
	}
	if o.Key == "" && st.opt.Key != "" && !input.ClearKey {
		if o.BaseURL != st.opt.BaseURL {
			return o, errors.New("服务地址已变更，请重新输入或移除密钥")
		}
		o.Key = st.opt.Key
	}
	return o, nil
}

func (s *Service) CheckModel(ctx context.Context, input ModelEdit) (string, error) {
	s.mu.Lock()
	opt, err := s.settings.resolve(input)
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	g, err := model.Connect(opt)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	start := time.Now()
	if err = g.CheckConnection(ctx); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", errors.New("等了 45 秒，模型还没回复。请稍后再试。")
		}
		if errors.Is(err, context.Canceled) {
			return "", errors.New("已取消测试。")
		}
		return "", err
	}
	return "连接成功 · " + time.Since(start).Round(time.Millisecond).String(), nil
}

// Saving switches the model only between tasks. Never share a previous
// conversation or pending voice capture with the new model.
func (s *Service) SaveModel(input ModelEdit) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.active != nil {
		return "", errors.New("请先停止当前任务")
	}
	if s.settings.loadErr != nil {
		return "", errors.New("请先修复配置文件并重启，原文件未修改")
	}
	o, err := s.settings.resolve(input)
	if err != nil {
		return "", err
	}
	g, err := model.Connect(o)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(s.settings.path) == "" {
		return "", errors.New("找不到配置目录")
	}
	if err = modelconfig.Save(s.settings.path, o); err != nil {
		return "", err
	}
	s.resetLocked()
	s.pendingVoice = nil
	s.client = g
	s.name = g.Label
	s.settings.opt = o
	s.settings.revision++
	s.configureLive()
	return s.name, nil
}
