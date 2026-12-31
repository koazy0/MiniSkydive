//go:build windows

package desktop

import (
	"context"
	"errors"
	"image"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var user = windows.NewLazySystemDLL("user32.dll")
var gdi = windows.NewLazySystemDLL("gdi32.dll")
var (
	metrics      = user.NewProc("GetSystemMetrics")
	rectOf       = user.NewProc("GetWindowRect")
	getDC        = user.NewProc("GetDC")
	releaseDC    = user.NewProc("ReleaseDC")
	compatibleDC = gdi.NewProc("CreateCompatibleDC")
	deleteDC     = gdi.NewProc("DeleteDC")
	createDIB    = gdi.NewProc("CreateDIBSection")
	deleteObject = gdi.NewProc("DeleteObject")
	selectObject = gdi.NewProc("SelectObject")
	stretchMode  = gdi.NewProc("SetStretchBltMode")
	stretchBlt   = gdi.NewProc("StretchBlt")
	flush        = gdi.NewProc("GdiFlush")
)

type native struct {
	browser  string
	handle   uintptr
	selected uintptr
	focus    uintptr
	pid      uint32
	refocus  bool
}

type bitmapInfo struct {
	size                                            uint32
	width, height                                   int32
	planes, bits                                    uint16
	compression, bytes, xppm, yppm, used, important uint32
}

func screenBounds() image.Rectangle {
	metric := func(key uintptr) int { n, _, _ := metrics.Call(key); return int(int32(n)) }
	x, y := metric(76), metric(77)
	return image.Rect(x, y, x+metric(78), y+metric(79))
}

func (n *native) grab(ctx context.Context) (monitor, error) {
	// The screen DC must be released on the thread that acquired it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var zero monitor
	fail := errors.New("Windows 桌面采集失败")
	b := screenBounds()
	if b.Empty() {
		return zero, fail
	}
	var r [4]int32
	if ok, _, _ := rectOf.Call(n.handle, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return zero, fail
	}
	blocked := image.Rect(int(r[0]), int(r[1]), int(r[2]), int(r[3]))
	img, err := copyPixels(ctx, 0, b)
	if err != nil {
		return zero, err
	}
	var after [4]int32
	if ok, _, _ := rectOf.Call(n.handle, uintptr(unsafe.Pointer(&after))); ok == 0 || after != r || screenBounds() != b {
		return zero, fail
	}
	return monitor{bounds: b, blocked: blocked, pixels: img}, nil
}

// copyPixels shares the GDI conversion path with the isolated input test.
// The caller holds the OS thread and supplies either a window client area
// or the physical virtual desktop rectangle for an approved task.
func copyPixels(ctx context.Context, surface uintptr, b image.Rectangle) (*image.RGBA, error) {
	fail := errors.New("Windows 画面读取失败")
	if b.Empty() {
		return nil, fail
	}
	longest := max(1280, b.Dx(), b.Dy())
	width, height := max(1, b.Dx()*1280/longest), max(1, b.Dy()*1280/longest)
	dc, _, _ := getDC.Call(surface)
	if dc == 0 {
		return nil, fail
	}
	defer releaseDC.Call(surface, dc)
	mem, _, _ := compatibleDC.Call(dc)
	if mem == 0 {
		return nil, fail
	}
	defer deleteDC.Call(mem)
	header := bitmapInfo{size: 40, width: int32(width), height: -int32(height), planes: 1, bits: 32}
	var ptr unsafe.Pointer
	bitmap, _, _ := createDIB.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&ptr)), 0, 0)
	if bitmap == 0 {
		return nil, fail
	}
	defer deleteObject.Call(bitmap)
	if ptr == nil {
		return nil, fail
	}
	old, _, _ := selectObject.Call(mem, bitmap)
	if old == 0 || old == ^uintptr(0) {
		return nil, fail
	}
	defer selectObject.Call(mem, old)
	stretchMode.Call(mem, 4)
	if ok, _, _ := stretchBlt.Call(mem, 0, 0, uintptr(width), uintptr(height), dc, uintptr(b.Min.X), uintptr(b.Min.Y), uintptr(b.Dx()), uintptr(b.Dy()), 0x00cc0020|0x40000000); ok == 0 {
		return nil, fail
	}
	if ok, _, _ := flush.Call(); ok == 0 {
		return nil, fail
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	pixels := unsafe.Slice((*byte)(ptr), len(img.Pix))
	for i := 0; i < len(pixels); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pixels[i+2], pixels[i+1], pixels[i], 255
	}
	return img, nil
}
