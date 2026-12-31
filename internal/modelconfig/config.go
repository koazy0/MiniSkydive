// SPDX-License-Identifier: Apache-2.0
// Package modelconfig owns the shared, user-specific HTTP model settings.
package modelconfig

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
	"miniskydive-go/model"
)

type document struct {
	Model struct {
		model.Options `yaml:",inline"`
		Protected     string `yaml:"api_key_dpapi,omitempty"`
	} `yaml:"model"`
}

func Path() (string, error) {
	if s := strings.TrimSpace(os.Getenv("MINISKYDIVE_CONFIG")); s != "" {
		return filepath.Abs(s)
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "MiniSkydive-Go", "config.yaml"), nil
}

// SpeechKey binds an encrypted recognition credential to its full endpoint.
func SpeechKey(data []byte, address string, decrypt bool) ([]byte, error) {
	return protect(data, "MiniSkydive-Go/recognition/"+address, decrypt)
}

func target(o model.Options) string { return "MiniSkydive-Go/" + o.BaseURL }

func Normalize(o model.Options) (model.Options, error) {
	o.ApplyTokenDefaults()
	var err error
	o.Protocol, o.BaseURL, err = model.NormalizeTarget(o.Protocol, o.BaseURL)
	if err != nil {
		return model.Options{}, err
	}
	o.Name = strings.TrimSpace(o.Name)
	o.Reflect = strings.TrimSpace(o.Reflect)
	o.Key = strings.TrimSpace(o.Key)
	o.Dialect = strings.TrimSpace(o.Dialect)
	if o.Dialect == "" {
		o.Dialect = "openai"
	}
	if o.Dialect != "openai" && o.Dialect != "deepseek" && o.Dialect != "vllm" && o.Dialect != "kimi" && o.Dialect != "upstream" && o.Dialect != "gemini" {
		return model.Options{}, errors.New("未知的模型参数格式")
	}
	if o.Protocol != model.Chat {
		o.Dialect = ""
	}
	if _, err = model.Connect(o); err != nil {
		return model.Options{}, err
	}
	return o, nil
}

// A config file is a complete profile. Never mix an unrelated environment
// credential with a base URL from a file. Only fall back if the file is absent.
func Load(path string) (model.Options, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		o := model.EnvironmentOptions()
		if o.BaseURL == "" && o.Name == "" {
			return model.Options{Protocol: model.Chat, Dialect: "openai"}, nil
		}
		if o.Dialect == "" {
			o.Dialect = "upstream"
		}
		opt, err := Normalize(o)
		if err != nil {
			return model.Options{Protocol: model.Chat, Dialect: "openai"}, nil
		}
		return opt, nil
	}
	if err != nil {
		return model.Options{}, errors.New("无法读取 config.yaml")
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil || len(b) > 65536 {
		return model.Options{}, errors.New("config.yaml 无法读取或过大")
	}
	var d document
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err = dec.Decode(&d); errors.Is(err, model.ErrTokenLimit) {
		return model.Options{}, model.ErrTokenLimit
	}
	if err != nil || dec.Decode(&struct{}{}) != io.EOF {
		return model.Options{}, errors.New("请检查 config.yaml 的字段和缩进")
	}
	o, err := Normalize(d.Model.Options)
	if err != nil {
		return model.Options{}, err
	}
	if secret := d.Model.Protected; secret != "" {
		if o.Key != "" {
			return model.Options{}, errors.New("请仅保留一种密钥字段")
		}
		blob, e := base64.StdEncoding.DecodeString(secret)
		if e != nil || len(blob) == 0 {
			return model.Options{}, errors.New("密钥格式无效")
		}
		val, e := protect(blob, target(o), true)
		if e != nil {
			return model.Options{}, errors.New("无法解密，请移除 api_key_dpapi 后重新填写密钥")
		}
		o.Key = string(val)
	}
	return o, nil
}

// Save never writes the plaintext key. Replace only after a complete write.
func Save(path string, opt model.Options) error {
	o, err := Normalize(opt)
	if err != nil {
		return err
	}
	var d document
	if o.Key != "" {
		encrypted, err := protect([]byte(o.Key), target(o), false)
		if err != nil {
			return errors.New("系统无法保护密钥，配置未保存")
		}
		d.Model.Protected = base64.StdEncoding.EncodeToString(encrypted)
		o.Key = ""
	}
	d.Model.Options = o
	raw, err := yaml.Marshal(d)
	if err != nil || len(raw) > 65536 {
		return errors.New("配置过大或格式无效")
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".model-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func Gateway() (*model.Gateway, error) {
	p, e := Path()
	if e != nil {
		return nil, e
	}
	o, e := Load(p)
	if e != nil {
		return nil, e
	}
	return model.Connect(o)
}
