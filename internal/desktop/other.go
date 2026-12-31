//go:build !windows

package desktop

import (
	"context"
	"errors"
	"image"

	"miniskydive-go/agent"
)

type native struct{ handle uintptr }

func (n *native) configureLaunch(string) ([]string, string) { return nil, "" }

func (n *native) escape() bool { return false }
func (n *native) grab(context.Context) (monitor, error) {
	return monitor{}, errors.New("Windows capture required")
}

func (n *native) dispatch(context.Context, image.Rectangle, agent.Action) error {
	return agent.ErrDenied
}
