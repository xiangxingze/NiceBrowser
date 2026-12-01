package storage

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// Cipher provides AES-256-GCM authenticated encryption for credentials and snapshots.
type Cipher struct {
	key [32]byte
}

// NewCipher derives a 256-bit key from the supplied master key material.
// An empty master key disables encryption (dev/ephemeral fallback only).
func NewCipher(masterKey string) *Cipher {
	if masterKey == "" {
		return nil
	}
	return &Cipher{
		key: sha256.Sum256([]byte("nicebrowser-v2:" + masterKey)),
	}
}

// EncryptString encrypts plaintext into a base64-encoded nonce||ciphertext payload.
func (c *Cipher) EncryptString(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if c == nil {
		return "plain:" + base64.StdEncoding.EncodeToString([]byte(plaintext)), nil
	}
	sealed, err := c.EncryptBytes([]byte(plaintext))
	if err != nil {
		return "", err
	}
	return "gcm:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptString decodes and decrypts a string produced by EncryptString.
func (c *Cipher) DecryptString(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	if len(encoded) > 6 && encoded[:6] == "plain:" {
		raw, err := base64.StdEncoding.DecodeString(encoded[6:])
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	if len(encoded) > 4 && encoded[:4] == "gcm:" {
		if c == nil {
			return "", errors.New("master key required to decrypt gcm payload")
		}
		raw, err := base64.StdEncoding.DecodeString(encoded[4:])
		if err != nil {
			return "", err
		}
		plain, err := c.DecryptBytes(raw)
		if err != nil {
			return "", err
		}
		return string(plain), nil
	}
	return "", fmt.Errorf("unsupported ciphertext envelope")
}

// EncryptBytes encrypts raw bytes with AES-256-GCM (12-byte random nonce prefix).
func (c *Cipher) EncryptBytes(plaintext []byte) ([]byte, error) {
	if c == nil {
		return nil, errors.New("cipher not initialized")
	}
	block, err := aes.NewCipher(c.key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// DecryptBytes decrypts a nonce||ciphertext payload produced by EncryptBytes.
func (c *Cipher) DecryptBytes(sealed []byte) ([]byte, error) {
	if c == nil {
		return nil, errors.New("cipher not initialized")
	}
	block, err := aes.NewCipher(c.key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, errors.New("ciphertext too short")
	}
	nonce := sealed[:gcm.NonceSize()]
	ciphertext := sealed[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ciphertext, nil)
}
