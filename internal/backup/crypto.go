// Package backup implements Kairo's end-to-end encrypted backup format (.kbk).
// A backup bundles the SQLite tables, the domain lists and the config file,
// compresses them with gzip and encrypts the result with AES-256-GCM using a
// key derived from an admin-supplied passphrase via Argon2id. The format is
// self-contained so a backup can be restored on any Kairo instance of the
// same or a newer format version.
package backup

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"

	"golang.org/x/crypto/argon2"
)

const (
	// formatMagic identifies a .kbk file. Future format revisions bump the
	// trailing digit and must still be rejected gracefully by older binaries.
	formatMagic = "KAIROBK1"

	saltLen  = 16
	nonceLen = 12
	keyLen   = 32

	// Argon2id parameters. 64 MiB keeps derivation under ~100ms on typical
	// VPS hardware while staying expensive to brute-force.
	argonTime   = 1
	argonMemory = 64 * 1024 // KiB
)

var (
	// ErrInvalidFormat means the data is not a Kairo backup (bad magic/truncated).
	ErrInvalidFormat = errors.New("not a kairo backup file")
	// ErrWrongPassword covers both a wrong passphrase and a tampered or
	// truncated payload: AES-GCM authentication fails for all three.
	ErrWrongPassword = errors.New("wrong password or corrupted backup")
)

// deriveKey stretches the passphrase into a 256-bit AES key with Argon2id.
func deriveKey(password, salt []byte) []byte {
	threads := runtime.NumCPU()
	if threads > 4 {
		threads = 4
	}
	if threads < 1 {
		threads = 1
	}
	return argon2.IDKey(password, salt, argonTime, argonMemory, uint8(threads), keyLen)
}

// Seal serializes, compresses and encrypts the bundle into the wire format:
// magic | salt | nonce | AES-256-GCM(gzip(JSON bundle)).
func Seal(password []byte, b *Bundle) ([]byte, error) {
	payload, err := json.Marshal(b)
	if err != nil {
		return nil, fmt.Errorf("encode bundle: %w", err)
	}

	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write(payload); err != nil {
		return nil, fmt.Errorf("compress bundle: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("compress bundle: %w", err)
	}

	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	nonce := make([]byte, nonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	gcm, err := newGCM(deriveKey(password, salt))
	if err != nil {
		return nil, err
	}

	out := make([]byte, 0, len(formatMagic)+saltLen+nonceLen+compressed.Len()+gcm.Overhead())
	out = append(out, formatMagic...)
	out = append(out, salt...)
	out = append(out, nonce...)
	return gcm.Seal(out, nonce, compressed.Bytes(), nil), nil
}

// Open decrypts and validates a .kbk payload into a Bundle. A wrong password
// and a corrupted file are indistinguishable by design (authenticated
// encryption); both yield ErrWrongPassword.
func Open(password []byte, data []byte) (*Bundle, error) {
	header := len(formatMagic) + saltLen + nonceLen
	if len(data) < header || !bytes.Equal(data[:len(formatMagic)], []byte(formatMagic)) {
		return nil, ErrInvalidFormat
	}

	salt := data[len(formatMagic):len(formatMagic)+saltLen]
	nonce := data[len(formatMagic)+saltLen : header]
	gcm, err := newGCM(deriveKey(password, salt))
	if err != nil {
		return nil, err
	}

	compressed, err := gcm.Open(nil, nonce, data[header:], nil)
	if err != nil {
		return nil, ErrWrongPassword
	}

	zr, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("decompress bundle: %w", err)
	}
	payload, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("decompress bundle: %w", err)
	}

	var b Bundle
	if err := json.Unmarshal(payload, &b); err != nil {
		return nil, fmt.Errorf("decode bundle: %w", err)
	}
	return &b, nil
}

// newGCM builds the AES-256-GCM AEAD from a derived key.
func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init gcm: %w", err)
	}
	return gcm, nil
}
