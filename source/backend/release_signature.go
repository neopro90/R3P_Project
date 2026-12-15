package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// releaseSigningPublicKeyHex is the Ed25519 public key that authenticates
// remotely downloaded R3P release artifacts. The private key must never be
// committed; see build/keys/ (ignored) and docs/RELEASE_SIGNING.md.
// It is a variable only so tests can inject a temporary key.
var releaseSigningPublicKeyHex = "721dff2160d4213a4f264c74bea3f7a74e4e10d8f66df1ffc8109ef1a0d5e905"

func parsedReleaseSigningPublicKey() (ed25519.PublicKey, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(releaseSigningPublicKeyHex))
	if err != nil {
		return nil, fmt.Errorf("decode release signing public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("release signing public key must be %d bytes, got %d", ed25519.PublicKeySize, len(raw))
	}
	return ed25519.PublicKey(raw), nil
}

func decodeDetachedSignature(raw []byte) ([]byte, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return nil, errors.New("empty release signature")
	}
	if sig, err := hex.DecodeString(value); err == nil {
		if len(sig) != ed25519.SignatureSize {
			return nil, fmt.Errorf("release signature must be %d bytes, got %d", ed25519.SignatureSize, len(sig))
		}
		return sig, nil
	}
	if sig, err := base64.StdEncoding.DecodeString(value); err == nil {
		if len(sig) != ed25519.SignatureSize {
			return nil, fmt.Errorf("release signature must be %d bytes, got %d", ed25519.SignatureSize, len(sig))
		}
		return sig, nil
	}
	return nil, errors.New("release signature is neither hex nor base64")
}

// verifyDetachedReleaseSignature verifies an artifact using the configured
// trusted R3P release public key.
func verifyDetachedReleaseSignature(artifactPath string, signature []byte) error {
	pub, err := parsedReleaseSigningPublicKey()
	if err != nil {
		return err
	}
	sig, err := decodeDetachedSignature(signature)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(artifactPath)
	if err != nil {
		return fmt.Errorf("read release artifact: %w", err)
	}
	if !ed25519.Verify(pub, data, sig) {
		return errors.New("release signature does not match the trusted R3P signing key")
	}
	return nil
}

// verifyRemoteReleaseSignature downloads a detached .sig sidecar from the
// release origin and verifies the local artifact. The supplied client must
// already be public-network hardened (newPublicHTTPClient in production).
func verifyRemoteReleaseSignature(client *http.Client, sigURL, artifactPath string) error {
	if client == nil {
		client = newPublicHTTPClient(publicClientOptions{Timeout: 10 * time.Second, AllowHTTP: false, MaxRedirects: 5})
	}
	req, err := http.NewRequest(http.MethodGet, sigURL, nil)
	if err != nil {
		return fmt.Errorf("create signature request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download release signature: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("release signature is unavailable (HTTP %d)", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return fmt.Errorf("read release signature: %w", err)
	}
	return verifyDetachedReleaseSignature(artifactPath, raw)
}
