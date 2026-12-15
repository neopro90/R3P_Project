package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReleaseSigningPublicKeyIsValid(t *testing.T) {
	if _, err := parsedReleaseSigningPublicKey(); err != nil {
		t.Fatalf("embedded release signing key is invalid: %v", err)
	}
}

func TestVerifyRemoteReleaseSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := releaseSigningPublicKeyHex
	releaseSigningPublicKeyHex = hex.EncodeToString(pub)
	t.Cleanup(func() { releaseSigningPublicKeyHex = oldKey })

	dir := t.TempDir()
	artifact := filepath.Join(dir, "artifact.bin")
	payload := []byte("trusted r3p release payload")
	if err := os.WriteFile(artifact, payload, 0600); err != nil {
		t.Fatal(err)
	}
	sigHex := hex.EncodeToString(ed25519.Sign(priv, payload))

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/artifact.bin.sig":
			_, _ = w.Write([]byte(sigHex + "\n"))
		case "/missing.sig":
			http.NotFound(w, r)
		case "/bad.sig":
			_, _ = w.Write([]byte("not-a-signature"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second

	if err := verifyRemoteReleaseSignature(client, server.URL+"/artifact.bin.sig", artifact); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if err := verifyRemoteReleaseSignature(client, server.URL+"/missing.sig", artifact); err == nil {
		t.Fatal("missing signature accepted")
	}
	if err := verifyRemoteReleaseSignature(client, server.URL+"/bad.sig", artifact); err == nil {
		t.Fatal("malformed signature accepted")
	}
	if err := os.WriteFile(artifact, []byte("tampered payload"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyRemoteReleaseSignature(client, server.URL+"/artifact.bin.sig", artifact); err == nil {
		t.Fatal("tampered artifact accepted")
	}
	if err := verifyDetachedReleaseSignature(artifact, []byte(strings.Repeat("00", ed25519.SignatureSize))); err == nil {
		t.Fatal("all-zero signature accepted")
	}
}
