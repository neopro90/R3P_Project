package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

const (
	// Encrypted backup layout:
	//   0..5   magic "R3PBAK"
	//   6      format version (currently 1)
	//   7      reserved flags (0)
	//   8..11  PBKDF2 iteration count, big endian uint32
	//   12..27 random salt (16 bytes)
	//   28..39 random nonce (12 bytes)
	//   40..   AES-256-GCM ciphertext followed by the 16-byte tag
	encryptedBackupMagic      = "R3PBAK"
	encryptedBackupVersion    = byte(1)
	encryptedBackupHeaderLen  = 6 + 1 + 1 + 4 + 16 + 12
	encryptedBackupSaltLen    = 16
	encryptedBackupNonceLen   = 12
	encryptedBackupIterations = 200000
	// Bounds protect against CPU-exhaustion via a malicious crafted header
	// while still allowing future stronger iteration counts.
	encryptedBackupMinIterations = 10000
	encryptedBackupMaxIterations = 1000000

	minBackupPassphraseLength = 10
)

func validateBackupPassphrase(passphrase string) error {
	if len(passphrase) < minBackupPassphraseLength {
		return fmt.Errorf("backup passphrase must be at least %d characters", minBackupPassphraseLength)
	}
	if len(passphrase) > 1024 {
		return errors.New("backup passphrase is too long")
	}
	return nil
}

// pbkdf2SHA256 implements PBKDF2 (RFC 8018) with HMAC-SHA256 using only the
// standard library, because the router build intentionally avoids new
// dependencies.
func pbkdf2SHA256(password, salt []byte, iterations, keyLen int) []byte {
	if iterations < 1 || keyLen <= 0 {
		return nil
	}
	prf := hmac.New(sha256.New, password)
	hLen := prf.Size()
	blocks := (keyLen + hLen - 1) / hLen
	dk := make([]byte, 0, blocks*hLen)
	u := make([]byte, hLen)
	t := make([]byte, hLen)
	var counter [4]byte
	for block := 1; block <= blocks; block++ {
		prf.Reset()
		_, _ = prf.Write(salt)
		binary.BigEndian.PutUint32(counter[:], uint32(block))
		_, _ = prf.Write(counter[:])
		u = prf.Sum(u[:0])
		copy(t, u)
		for i := 1; i < iterations; i++ {
			prf.Reset()
			_, _ = prf.Write(u)
			u = prf.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

// encryptBackupBytes encrypts plaintext with AES-256-GCM. The key is derived
// with PBKDF2-HMAC-SHA256. A fresh random salt and nonce are used per call and
// the header is authenticated as additional data.
func encryptBackupBytes(plaintext []byte, passphrase string) ([]byte, error) {
	if err := validateBackupPassphrase(passphrase); err != nil {
		return nil, err
	}
	salt := make([]byte, encryptedBackupSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate backup salt: %w", err)
	}
	nonce := make([]byte, encryptedBackupNonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate backup nonce: %w", err)
	}
	key := pbkdf2SHA256([]byte(passphrase), salt, encryptedBackupIterations, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("initialize backup cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("initialize backup AEAD: %w", err)
	}

	header := make([]byte, encryptedBackupHeaderLen)
	copy(header[0:6], encryptedBackupMagic)
	header[6] = encryptedBackupVersion
	header[7] = 0
	binary.BigEndian.PutUint32(header[8:12], uint32(encryptedBackupIterations))
	copy(header[12:28], salt)
	copy(header[28:40], nonce)

	sealed := gcm.Seal(nil, nonce, plaintext, header)
	out := make([]byte, 0, len(header)+len(sealed))
	out = append(out, header...)
	out = append(out, sealed...)
	return out, nil
}

// decryptBackupBytes authenticates and decrypts a backup produced by
// encryptBackupBytes.
func decryptBackupBytes(payload []byte, passphrase string) ([]byte, error) {
	if len(payload) < encryptedBackupHeaderLen {
		return nil, errors.New("encrypted backup is truncated")
	}
	if !bytes.Equal(payload[0:6], []byte(encryptedBackupMagic)) {
		return nil, errors.New("not an R3P encrypted backup")
	}
	if payload[6] != encryptedBackupVersion {
		return nil, errors.New("unsupported encrypted backup version")
	}
	iterations := int(binary.BigEndian.Uint32(payload[8:12]))
	if iterations < encryptedBackupMinIterations || iterations > encryptedBackupMaxIterations {
		return nil, errors.New("encrypted backup has an unsafe iteration count")
	}
	header := payload[:encryptedBackupHeaderLen]
	salt := payload[12:28]
	nonce := payload[28:40]
	key := pbkdf2SHA256([]byte(passphrase), salt, iterations, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("invalid encrypted backup key")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("invalid encrypted backup parameters")
	}
	plaintext, err := gcm.Open(nil, nonce, payload[encryptedBackupHeaderLen:], header)
	if err != nil {
		return nil, errors.New("invalid backup passphrase or corrupted backup")
	}
	return plaintext, nil
}

func encryptBackupFile(srcPath, destPath, passphrase string) error {
	plaintext, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	encrypted, err := encryptBackupBytes(plaintext, passphrase)
	if err != nil {
		return err
	}
	return os.WriteFile(destPath, encrypted, 0600)
}

func decryptBackupFileToFile(srcPath, destPath, passphrase string) error {
	payload, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	plaintext, err := decryptBackupBytes(payload, passphrase)
	if err != nil {
		return err
	}
	return os.WriteFile(destPath, plaintext, 0600)
}

func isEncryptedBackupFile(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	prefix := make([]byte, len(encryptedBackupMagic))
	n, err := f.Read(prefix)
	if err != nil && n == 0 {
		return false, nil
	}
	return n == len(encryptedBackupMagic) && bytes.Equal(prefix, []byte(encryptedBackupMagic)), nil
}
