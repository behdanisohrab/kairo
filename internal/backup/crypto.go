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

	"golang.org/x/crypto/argon2"
)

const (
	// formatMagic identifies a v2 .kbk file: fixed Argon2id parallelism (4)
	// and header authenticated as AES-GCM AAD.
	formatMagic = "KAIROBK2"
	// legacyFormatMagic identifies v1 .kbk files created before Argon2id
	// parallelism was fixed and AAD was added. Kept readable for migration.
	legacyFormatMagic = "KAIROBK1"

	saltLen  = 16
	nonceLen = 12
	keyLen   = 32

	// Argon2id parameters. Fixed parallelism ensures backups remain portable
	// across machines with different CPU counts. 64 MiB keeps derivation under
	// ~100ms on typical VPS hardware while staying expensive to brute-force.
	argonTime    = 1
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 4

	// maxDecompressedSize caps gzip decompression to prevent zip bombs from
	// exhausting server memory during preview or restore.
	maxDecompressedSize = 512 << 20 // 512 MiB
)

var (
	// ErrInvalidFormat means the data is not a Kairo backup (bad magic/truncated).
	ErrInvalidFormat = errors.New("not a kairo backup file")
	// ErrWrongPassword covers both a wrong passphrase and a tampered or
	// truncated payload: AES-GCM authentication fails for all three.
	ErrWrongPassword = errors.New("wrong password or corrupted backup")
)

// deriveKey stretches the passphrase into a 256-bit AES key with Argon2id.
func deriveKey(password, salt []byte, threads uint8) []byte {
	return argon2.IDKey(password, salt, argonTime, argonMemory, threads, keyLen)
}

// Seal serializes, compresses and encrypts the bundle into the wire format:
// magic | salt | nonce | AES-256-GCM(gzip(JSON bundle), aad=header).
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

	gcm, err := newGCM(deriveKey(password, salt, argonThreads))
	if err != nil {
		return nil, err
	}

	headerLen := len(formatMagic) + saltLen + nonceLen
	out := make([]byte, 0, headerLen+compressed.Len()+gcm.Overhead())
	out = append(out, formatMagic...)
	out = append(out, salt...)
	out = append(out, nonce...)
	header := out[:headerLen]

	return gcm.Seal(out, nonce, compressed.Bytes(), header), nil
}

// Open decrypts and validates a .kbk payload into a Bundle. A wrong password
// and a corrupted file are indistinguishable by design (authenticated
// encryption); both yield ErrWrongPassword. Supports both v2 and legacy v1
// .kbk files.
func Open(password, data []byte) (*Bundle, error) {
	headerLen := len(formatMagic) + saltLen + nonceLen
	if len(data) < headerLen {
		return nil, ErrInvalidFormat
	}

	magic := data[:len(formatMagic)]
	isV2 := bytes.Equal(magic, []byte(formatMagic))

	isV1 := bytes.Equal(magic, []byte(legacyFormatMagic))
	if !isV2 && !isV1 {
		return nil, ErrInvalidFormat
	}

	salt := data[len(formatMagic) : len(formatMagic)+saltLen]
	nonce := data[len(formatMagic)+saltLen : headerLen]
	ciphertext := data[headerLen:]

	var compressed []byte

	if isV2 {
		gcm, err := newGCM(deriveKey(password, salt, argonThreads))
		if err != nil {
			return nil, err
		}

		compressed, err = gcm.Open(nil, nonce, ciphertext, data[:headerLen])
		if err != nil {
			return nil, ErrWrongPassword
		}
	} else {
		// Legacy v1 files derived parallelism from runtime.NumCPU() (clamped 1..4)
		// and passed nil AAD. Try 4 first, then 1..3 for cross-host compatibility.
		var decrypted []byte

		for _, threads := range []uint8{4, 1, 2, 3} {
			gcm, err := newGCM(deriveKey(password, salt, threads))
			if err != nil {
				return nil, err
			}

			if pt, err := gcm.Open(nil, nonce, ciphertext, nil); err == nil {
				decrypted = pt
				break
			}
		}

		if decrypted == nil {
			return nil, ErrWrongPassword
		}

		compressed = decrypted
	}

	zr, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("decompress bundle: %w", err)
	}
	defer zr.Close()

	payload, err := io.ReadAll(io.LimitReader(zr, maxDecompressedSize+1))
	if err != nil {
		return nil, fmt.Errorf("decompress bundle: %w", err)
	}

	if len(payload) > maxDecompressedSize {
		return nil, fmt.Errorf("decompress bundle: payload exceeds %d bytes limit", maxDecompressedSize)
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
