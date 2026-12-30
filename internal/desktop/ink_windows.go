//go:build windows

// SPDX-License-Identifier: Apache-2.0
// Windows implementation of MiniSkydive's temporary ink operations. See NOTICE.
package desktop

import (
	"context"
	"errors"
	"golang.org/x/sys/windows"
	"image"
	"miniskydive-go/agent"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

var marks = struct {
	sync.Mutex
	open map[chan struct{}]bool
}{open: map[chan struct{}]bool{}}
var errLayer = errors.New("未能建立临时标注层，已取消标注")
var colors = map[string]uintptr{
	"coral": 0x4c57ff, "gold": 0x3fd2ff, "sky": 0xff8d16, "mint": 0x8abd00,
	"rose": 0x7435fc, "violet": 0xe85577, "amber": 0x0093ff, "white": 0xffffff,
	"ink": 0x382620, "black": 0x010101,
}

// Every layer has a short lifetime, no input surface and no activation.
// Do not keep it tied to the model turn: the task can end immediately after drawing.
func (n *native) annotate(ctx context.Context, b image.Rectangle, a agent.Action) error {
	if err := n.guard(ctx, b); err != nil {
		return err
	}
	marks.Lock()
	if a.Op == "clear" {
		for stop := range marks.open {
			close(stop)
			delete(marks.open, stop)
		}
		marks.Unlock()
		return nil
	}
	if len(marks.open) >= 24 || a.Ink == nil || a.Ink.TTL < 200 || a.Ink.TTL > 30000 {
		marks.Unlock()
		return agent.ErrDenied
	}
	stop := make(chan struct{})
	marks.open[stop] = true
	marks.Unlock()
	ready := make(chan error, 1)
	go func() {
		defer func() { marks.Lock(); delete(marks.open, stop); marks.Unlock() }()
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		window, err := showInk(ctx, b, a)
		ready <- err
		if err != nil {
			return
		}
		defer user.NewProc("DestroyWindow").Call(window)
		timer := time.NewTimer(time.Duration(a.Ink.TTL) * time.Millisecond)
		defer timer.Stop()
		tick := time.NewTicker(33 * time.Millisecond)
		defer tick.Stop()
		peek := user.NewProc("PeekMessageW")
		dispatch := user.NewProc("DispatchMessageW")
		for {
			select {
			case <-stop:
				return
			case <-timer.C:
				return
			case <-tick.C:
				if n.escape() || screenBounds() != b {
					return
				}
				var msg [8]uintptr
				for {
					ok, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), window, 0, 0, 1)
					if ok == 0 {
						break
					}
					dispatch.Call(uintptr(unsafe.Pointer(&msg)))
				}
			}
		}
	}()
	return <-ready
}

func inkBounds(b image.Rectangle, a agent.Action) image.Rectangle {
	if a.Op == "caption" || a.Op == "label" {
		w, h := min(800, b.Dx()), min(180, b.Dy())
		x, y := b.Min.X+(b.Dx()-w)/2, b.Max.Y-h
		if a.Op == "label" {
			p := a.Ink.Points[0]
			x = min(max(p.X, b.Min.X), b.Max.X-w)
			y = min(max(p.Y-30, b.Min.Y), b.Max.Y-h)
		}
		return image.Rect(x, y, x+w, y+h)
	}
	var r image.Rectangle
	pad := a.Ink.Width + 3
	for _, p := range a.InkPath() {
		r = r.Union(image.Rect(p.X-pad, p.Y-pad, p.X+pad+1, p.Y+pad+1))
	}
	return r.Intersect(b)
}

// Paint to an offscreen DIB. The test exercises this path without opening
// any windows, capturing the desktop, or sending operating system input.
func renderInk(r image.Rectangle, a agent.Action, show func(uintptr, []byte) error) error {
	w, h := r.Dx(), r.Dy()
	if r.Empty() || w > 16384 || h > 16384 || w*h > 16777216 {
		return errLayer
	}
	dc, _, _ := compatibleDC.Call(0)
	if dc == 0 {
		return errLayer
	}
	defer deleteDC.Call(dc)
	header := bitmapInfo{size: 40, width: int32(w), height: -int32(h), planes: 1, bits: 32}
	var ptr unsafe.Pointer
	bm, _, _ := createDIB.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&ptr)), 0, 0)
	if bm == 0 || ptr == nil {
		return errLayer
	}
	defer deleteObject.Call(bm)
	prev, _, _ := selectObject.Call(dc, bm)
	defer selectObject.Call(dc, prev)
	pix := unsafe.Slice((*byte)(ptr), w*h*4)
	clear(pix)
	col, ok := colors[a.Ink.Color]
	if !ok {
		return agent.ErrSyntax
	}
	if a.Op == "caption" || a.Op == "label" {
		text, e := windows.UTF16FromString(a.Ink.Text)
		if e != nil {
			return agent.ErrSyntax
		}
		font, _, _ := gdi.NewProc("CreateFontW").Call(23, 0, 0, 0, 650, 0, 0, 0, 1, 0, 0, 4, 0, 0)
		if font == 0 {
			return errLayer
		}
		defer deleteObject.Call(font)
		old, _, _ := selectObject.Call(dc, font)
		defer selectObject.Call(dc, old)
		if a.Ink.Background == "off" {
			gdi.NewProc("SetBkMode").Call(dc, 1)
		} else {
			gdi.NewProc("SetBkColor").Call(dc, 0x38261a)
		}
		gdi.NewProc("SetTextColor").Call(dc, col)
		flags := uintptr(0x10 | 0x800)
		rect := [4]int32{0, 0, int32(w), int32(h)}
		if a.Op == "caption" {
			flags |= 1
			rect[1] = int32(max(0, h-100))
		}
		if n, _, _ := user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)-1), uintptr(unsafe.Pointer(&rect)), flags); n == 0 {
			return errLayer
		}
	} else {
		var pts [][2]int32
		for _, p := range a.InkPath() {
			pts = append(pts, [2]int32{int32(p.X - r.Min.X), int32(p.Y - r.Min.Y)})
		}
		if len(pts) < 2 {
			return agent.ErrSyntax
		}
		pen, _, _ := gdi.NewProc("CreatePen").Call(0, uintptr(a.Ink.Width), col)
		if pen == 0 {
			return errLayer
		}
		defer deleteObject.Call(pen)
		old, _, _ := selectObject.Call(dc, pen)
		defer selectObject.Call(dc, old)
		if ok, _, _ := gdi.NewProc("Polyline").Call(dc, uintptr(unsafe.Pointer(&pts[0][0])), uintptr(len(pts))); ok == 0 {
			return errLayer
		}
	}
	flush.Call()
	alpha := 255
	if a.Op == "marker" {
		alpha = 106
	}
	for i := 0; i < len(pix); i += 4 {
		if pix[i]|pix[i+1]|pix[i+2] == 0 {
			continue
		}
		for j := 0; j < 3; j++ {
			pix[i+j] = byte(int(pix[i+j]) * alpha / 255)
		}
		pix[i+3] = byte(alpha)
	}
	return show(dc, pix)
}

func showInk(ctx context.Context, b image.Rectangle, a agent.Action) (uintptr, error) {
	r := inkBounds(b, a)
	var hwnd uintptr
	err := renderInk(r, a, func(dc uintptr, _ []byte) error {
		if ctx.Err() != nil || screenBounds() != b {
			return agent.ErrStale
		}
		class, _ := windows.UTF16PtrFromString("STATIC")
		// WS_EX_LAYERED | NOACTIVATE | TRANSPARENT | TOOLWINDOW | TOPMOST
		hwnd, _, _ = user.NewProc("CreateWindowExW").Call(0x080800a8, uintptr(unsafe.Pointer(class)), 0, 0x80000000, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), 0, 0, 0, 0)
		if hwnd == 0 {
			return errLayer
		}
		dst := [2]int32{int32(r.Min.X), int32(r.Min.Y)}
		size := [2]int32{int32(r.Dx()), int32(r.Dy())}
		src := [2]int32{}
		blend := [4]byte{0, 0, 255, 1}
		// Avoid feeding the layer back to the model in a later capture.
		if ok, _, _ := user.NewProc("SetWindowDisplayAffinity").Call(hwnd, 0x11); ok == 0 {
			return errLayer
		}
		if ok, _, _ := user.NewProc("UpdateLayeredWindow").Call(hwnd, 0, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&size)), dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2); ok == 0 {
			return errLayer
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		user.NewProc("ShowWindow").Call(hwnd, 4)
		return nil
	})
	if err != nil && hwnd != 0 {
		user.NewProc("DestroyWindow").Call(hwnd)
		hwnd = 0
	}
	return hwnd, err
}
