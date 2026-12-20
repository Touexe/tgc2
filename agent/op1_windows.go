package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"syscall"
	"unsafe"
)

// imageSender is the upload capability the desktop image command needs;
// *Client implements it, test fakes can omit it.
type imageSender interface {
	SendImage(ctx context.Context, data []byte) error
}

// op1 handles the desktop image command (address injected by the builder):
// copy every connected display via GDI, encode as PNG, upload to the
// authorized chat with size-based delivery (Client.SendImage).
func (d *dispatcher) op1(ctx context.Context, msg *Message, args string) error {
	up, ok := d.client.(imageSender)
	if !ok {
		return fmt.Errorf("image sending is not supported by this client")
	}
	data, err := desktopImagePNG()
	if err != nil {
		return err
	}
	return up.SendImage(ctx, data)
}

// Request true-DPI awareness so GDI coordinates are native pixels rather
// than scaled values on high-DPI displays. Best-effort: if it fails, the
// scaled metrics are used consistently for both query and blit.
func init() {
	user32 := syscall.NewLazyDLL("user32.dll")
	if proc := user32.NewProc("SetProcessDPIAware"); proc.Find() == nil {
		syscall.SyscallN(proc.Addr())
	}
}

// Virtual-screen metrics: the union of all monitor bounds (design D5).
const (
	smXVirtual  = 76
	smYVirtual  = 77
	smCXVirtual = 78
	smCYVirtual = 79
)

// srcCopy is the BitBlt raster-op for a plain pixel copy (SRCCOPY).
const srcCopy = 0x00CC0020

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// desktopImagePNG copies the virtual screen (all displays) via GDI and
// returns PNG bytes. The sequence mirrors the battle-tested one from the
// replaced dependency: GetDC(desktop) -> compatible DC/bitmap ->
// SelectObject -> BitBlt -> GetDIBits -> BGRA to RGBA -> PNG. The pixel
// buffer is plain Go memory, passed to GetDIBits in the call expression so
// the object stays alive and pinned for the duration of the syscall.
func desktopImagePNG() ([]byte, error) {
	user32 := syscall.NewLazyDLL("user32.dll")
	gdi32 := syscall.NewLazyDLL("gdi32.dll")

	getDesktopWindow := user32.NewProc("GetDesktopWindow")
	getDC := user32.NewProc("GetDC")
	releaseDC := user32.NewProc("ReleaseDC")
	getSystemMetrics := user32.NewProc("GetSystemMetrics")
	createCompatibleDC := gdi32.NewProc("CreateCompatibleDC")
	createCompatibleBitmap := gdi32.NewProc("CreateCompatibleBitmap")
	selectObject := gdi32.NewProc("SelectObject")
	bitBlt := gdi32.NewProc("BitBlt")
	deleteObject := gdi32.NewProc("DeleteObject")
	deleteDC := gdi32.NewProc("DeleteDC")
	getDIBits := gdi32.NewProc("GetDIBits")

	x, _, _ := syscall.SyscallN(getSystemMetrics.Addr(), uintptr(smXVirtual))
	y, _, _ := syscall.SyscallN(getSystemMetrics.Addr(), uintptr(smYVirtual))
	w, _, _ := syscall.SyscallN(getSystemMetrics.Addr(), uintptr(smCXVirtual))
	h, _, _ := syscall.SyscallN(getSystemMetrics.Addr(), uintptr(smCYVirtual))
	if w == 0 || h == 0 {
		return nil, fmt.Errorf("no active displays")
	}

	desktop, _, _ := syscall.SyscallN(getDesktopWindow.Addr())
	deskDC, _, _ := syscall.SyscallN(getDC.Addr(), desktop)
	if deskDC == 0 {
		return nil, fmt.Errorf("device context unavailable")
	}
	memDC, _, _ := syscall.SyscallN(createCompatibleDC.Addr(), deskDC)
	if memDC == 0 {
		syscall.SyscallN(releaseDC.Addr(), desktop, deskDC)
		return nil, fmt.Errorf("device context allocation failed")
	}
	bmp, _, _ := syscall.SyscallN(createCompatibleBitmap.Addr(), deskDC, w, h)
	if bmp == 0 {
		syscall.SyscallN(deleteDC.Addr(), memDC)
		syscall.SyscallN(releaseDC.Addr(), desktop, deskDC)
		return nil, fmt.Errorf("bitmap allocation failed")
	}
	cleanup := func() {
		syscall.SyscallN(deleteObject.Addr(), bmp)
		syscall.SyscallN(deleteDC.Addr(), memDC)
		syscall.SyscallN(releaseDC.Addr(), desktop, deskDC)
	}
	defer cleanup()

	old, _, _ := syscall.SyscallN(selectObject.Addr(), memDC, bmp)
	if old == 0 {
		return nil, fmt.Errorf("bitmap selection failed")
	}
	defer syscall.SyscallN(selectObject.Addr(), memDC, old)

	// Coordinates are virtual-screen-relative; the desktop DC origin is the
	// virtual screen origin, so the metrics feed straight in as UINTs.
	if r, _, _ := syscall.SyscallN(bitBlt.Addr(), memDC, 0, 0, w, h, deskDC,
		uintptr(int32(x)), uintptr(int32(y)), uintptr(srcCopy)); r == 0 {
		return nil, fmt.Errorf("blit failed")
	}

	bufSize := ((w*32 + 31) / 32) * 4 * h
	buf := make([]byte, bufSize)

	var header bitmapInfoHeader
	header.Size = uint32(unsafe.Sizeof(header))
	header.Width = int32(w)
	header.Height = -int32(h) // negative = top-down rows
	header.Planes = 1
	header.BitCount = 32
	header.Compression = 0 // uncompressed RGB

	if r, _, _ := syscall.SyscallN(getDIBits.Addr(), deskDC, bmp, 0, h,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&header)), 0); r == 0 {
		return nil, fmt.Errorf("pixel read failed")
	}

	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	for i := 0; i+3 < len(buf) && i+3 < len(img.Pix); i += 4 {
		// 32bpp uncompressed rows are B,G,R,unused -> RGBA with A=255
		img.Pix[i+0] = buf[i+2]
		img.Pix[i+1] = buf[i+1]
		img.Pix[i+2] = buf[i+0]
		img.Pix[i+3] = 0xFF
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode failed: %w", err)
	}
	return out.Bytes(), nil
}
