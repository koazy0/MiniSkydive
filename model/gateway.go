package model

import (
	"os"
	"strings"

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

func FromEnvironment() (*Gateway, error) {
	name := strings.TrimSpace(os.Getenv("MINISKYDIVE_MODEL"))
	c, err := New(os.Getenv("MINISKYDIVE_BASE_URL"), name, os.Getenv("MINISKYDIVE_API_KEY"))
	if err != nil {
		return nil, err
	}
	c.SetDialect(os.Getenv("MINISKYDIVE_DIALECT"))
	g := &Gateway{FastModel: c, Reflector: c, Host: c.Host(), Label: name}
	if other := strings.TrimSpace(os.Getenv("MINISKYDIVE_REFLECT_MODEL")); other != "" && other != name {
		r := *c
		r.model = other
		g.Reflector = &r
		g.Label = name + " / " + other
	}
	return g, nil
}
