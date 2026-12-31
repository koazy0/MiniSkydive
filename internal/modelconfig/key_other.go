// SPDX-License-Identifier: Apache-2.0
//go:build !windows

package modelconfig

import "errors"

func protect([]byte, string, bool) ([]byte, error) { return nil, errors.New("DPAPI 仅支持 Windows") }
