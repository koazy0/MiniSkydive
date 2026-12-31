// SPDX-License-Identifier: Apache-2.0
//go:build windows

package modelconfig

import (
	"errors"
	"golang.org/x/sys/windows"
	"unsafe"
)

// Use per-user DPAPI with the model service address as additional entropy.
func protect(src []byte, scope string, decrypt bool) ([]byte, error) {
	if len(src) == 0 || scope == "" {
		return nil, errors.New("缺少密钥或服务地址")
	}
	blob := func(b []byte) *windows.DataBlob { return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]} }
	var out windows.DataBlob
	var err error
	if decrypt {
		err = windows.CryptUnprotectData(blob(src), nil, blob([]byte(scope)), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptProtectData(blob(src), nil, blob([]byte(scope)), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	data := unsafe.Slice(out.Data, out.Size)
	defer clear(data)
	return append([]byte(nil), data...), nil
}
