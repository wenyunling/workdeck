//go:build !windows

package store

func protectBytes(plain []byte) (enc bool, out []byte, err error) {
	if len(plain) == 0 {
		return false, nil, nil
	}
	cp := make([]byte, len(plain))
	copy(cp, plain)
	return false, cp, nil
}

func unprotectBytes(_ bool, cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, nil
	}
	cp := make([]byte, len(cipher))
	copy(cp, cipher)
	return cp, nil
}
