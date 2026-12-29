package continuity

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"path/filepath"
)

// Require a separately provisioned controller key. Never create a replacement
// when the key is unavailable. Bind ciphertext to its canonical directory.
func envelope(dir, work string) (cipher.AEAD, error) {
	path := os.Getenv("ORCH_RESTART_KEY")
	real, e := filepath.EvalSymlinks(path)
	if e != nil || real != path || !filepath.IsAbs(path) {
		return nil, ErrState
	}
	for _, root := range []string{dir, work} {
		rel, e := filepath.Rel(root, path)
		if e != nil || filepath.IsLocal(rel) {
			return nil, ErrState
		}
	}
	f, e := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if e != nil {
		return nil, ErrState
	}
	defer f.Close()
	if !private(f, false) {
		return nil, ErrState
	}
	key, e := io.ReadAll(io.LimitReader(f, 33))
	defer clear(key)
	if e != nil || len(key) != 32 {
		return nil, ErrState
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, ErrState
	}
	return cipher.NewGCM(block)
}
func seal(a cipher.AEAD, dir string, data []byte) ([]byte, error) {
	nonce := make([]byte, a.NonceSize())
	if _, e := io.ReadFull(rand.Reader, nonce); e != nil {
		return nil, ErrState
	}
	return a.Seal(nonce, nonce, data, []byte(dir)), nil
}
