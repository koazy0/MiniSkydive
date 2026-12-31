package model

import (
	"errors"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
	"miniskydive-go/agent"
)

// Gateway composes two strategies. By default both phases reuse one connection
// pool and model ID. A second model is always served from the same approved host.
type Gateway struct {
	agent.FastModel
	agent.Reflector
	Host  string
	Label string
}

type Options struct {
	Protocol         Protocol   `yaml:"protocol"`
	BaseURL          string     `yaml:"base_url"`
	Name             string     `yaml:"name"`
	Reflect          string     `yaml:"reflect_model,omitempty"`
	FastMaxTokens    TokenLimit `yaml:"fast_max_tokens"`
	ReflectMaxTokens TokenLimit `yaml:"reflect_max_tokens"`
	Dialect          string     `yaml:"dialect,omitempty"`
	Key              string     `yaml:"api_key,omitempty" json:"-"`
}

type TokenLimit int

var ErrTokenLimit = errors.New("fast_max_tokens 和 reflect_max_tokens 必须是正整数。")

// yaml.v3 would silently truncate a fractional scalar decoded into int.
func (n *TokenLimit) UnmarshalYAML(node *yaml.Node) error {
	var value int
	if node.ShortTag() != "!!int" || node.Decode(&value) != nil || value <= 0 {
		return ErrTokenLimit
	}
	*n = TokenLimit(value)
	return nil
}

const (
	DefaultFastMaxTokens    = 4096
	DefaultReflectMaxTokens = 16384
)

// ApplyTokenDefaults keeps profiles created before the limits were exposed
// compatible with both clients and programmatic callers.
func (o *Options) ApplyTokenDefaults() {
	if o.FastMaxTokens == 0 {
		o.FastMaxTokens = DefaultFastMaxTokens
	}
	if o.ReflectMaxTokens == 0 {
		o.ReflectMaxTokens = DefaultReflectMaxTokens
	}
}

func EnvironmentOptions() Options {
	return Options{Protocol: Protocol(os.Getenv("MINISKYDIVE_PROTOCOL")), BaseURL: os.Getenv("MINISKYDIVE_BASE_URL"), Name: os.Getenv("MINISKYDIVE_MODEL"), Key: os.Getenv("MINISKYDIVE_API_KEY"), Dialect: os.Getenv("MINISKYDIVE_DIALECT"), Reflect: os.Getenv("MINISKYDIVE_REFLECT_MODEL")}
}

func FromEnvironment() (*Gateway, error) { return Connect(EnvironmentOptions()) }

func Connect(opt Options) (*Gateway, error) {
	opt.ApplyTokenDefaults()
	if opt.FastMaxTokens < 1 || opt.ReflectMaxTokens < 1 {
		return nil, errors.New("快速执行和深度推理的输出上限都要填正整数。")
	}
	p, base, err := NormalizeTarget(opt.Protocol, opt.BaseURL)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(opt.Name)
	if name == "" || len(name) > 256 || len(opt.Reflect) > 256 || len(base) > 2048 || len(opt.Key) > 8192 || strings.ContainsAny(name+opt.Reflect+opt.Key, "\r\n\x00") {
		return nil, errors.New("请检查模型名称和密钥")
	}
	c, err := New(base, name, strings.TrimSpace(opt.Key))
	if err != nil {
		return nil, err
	}
	c.protocol = p
	c.fastMaxTokens, c.reflectMaxTokens = int(opt.FastMaxTokens), int(opt.ReflectMaxTokens)
	c.endpoint = strings.TrimSuffix(c.endpoint, Chat.suffix()) + p.suffix()
	c.SetDialect(opt.Dialect)
	g := &Gateway{FastModel: c, Reflector: c, Host: c.Host(), Label: name}
	if other := strings.TrimSpace(opt.Reflect); other != "" && other != name {
		r := *c
		r.model = other
		g.Reflector = &r
		g.Label = name + " / " + other
	}
	return g, nil
}
