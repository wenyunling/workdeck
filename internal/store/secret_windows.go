//go:build windows

package store

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modCrypt32             = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtectData   = modCrypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = modCrypt32.NewProc("CryptUnprotectData")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func newBlob(d []byte) *dataBlob {
	if len(d) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{
		cbData: uint32(len(d)),
		pbData: &d[0],
	}
}

func (b *dataBlob) toBytes() []byte {
	if b.cbData == 0 || b.pbData == nil {
		return nil
	}
	out := make([]byte, b.cbData)
	copy(out, unsafe.Slice(b.pbData, b.cbData))
	return out
}

func protectBytes(plain []byte) (enc bool, out []byte, err error) {
	if len(plain) == 0 {
		return false, nil, nil
	}
	var outBlob dataBlob
	r, _, callErr := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(newBlob(plain))),
		0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 {
		return false, nil, callErr
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(outBlob.pbData)))
	return true, outBlob.toBytes(), nil
}

func unprotectBytes(enc bool, cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, nil
	}
	if !enc {
		return cipher, nil
	}
	var outBlob dataBlob
	r, _, callErr := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(newBlob(cipher))),
		0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 {
		return nil, callErr
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(outBlob.pbData)))
	return outBlob.toBytes(), nil
}
