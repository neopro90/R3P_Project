package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestGenerateSelfSignedCertificate(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "api.crt")
	keyPath := filepath.Join(dir, "api.key")
	if err := generateSelfSignedCertificate(certPath, keyPath); err != nil {
		t.Fatalf("generate certificate: %v", err)
	}
	if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
		t.Fatalf("generated key pair is invalid: %v", err)
	}
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatalf("read certificate: %v", err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("certificate is not PEM encoded")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	if err := cert.VerifyHostname("localhost"); err != nil {
		t.Fatalf("certificate does not cover localhost: %v", err)
	}
	if runtime.GOOS != "windows" {
		keyInfo, err := os.Stat(keyPath)
		if err != nil {
			t.Fatalf("stat private key: %v", err)
		}
		if keyInfo.Mode().Perm() != 0600 {
			t.Fatalf("private key mode = %04o, want 0600", keyInfo.Mode().Perm())
		}
	}
	if err := generateSelfSignedCertificate(certPath, keyPath); err != nil {
		t.Fatalf("reusing valid key pair: %v", err)
	}
}

func TestGenerateSelfSignedCertificateRejectsPartialPair(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "api.crt")
	keyPath := filepath.Join(dir, "api.key")
	if err := os.WriteFile(certPath, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := generateSelfSignedCertificate(certPath, keyPath); err == nil {
		t.Fatal("expected partial certificate pair to be rejected")
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("unexpected key file state: %v", err)
	}
}

func TestCertificateDDNSHostname(t *testing.T) {
	cases := []struct {
		provider string
		domain   string
		want     string
	}{
		{"duckdns", "r3pminisever", "r3pminisever.duckdns.org"},
		{"duckdns", "r3pminisever.duckdns.org", "r3pminisever.duckdns.org"},
		{"duckdns", "https://r3pminisever.duckdns.org/", "r3pminisever.duckdns.org"},
		{"duckdns", "bad/domain", ""},
		{"duckdns", "-bad", ""},
		{"noip", "r3p.example.com", "r3p.example.com"},
		{"", "r3p.example.com", ""},
		{"custom", "singlelabel", ""},
	}
	for _, tc := range cases {
		if got := certificateDDNSHostname(tc.provider, tc.domain); got != tc.want {
			t.Errorf("certificateDDNSHostname(%q, %q) = %q, want %q", tc.provider, tc.domain, got, tc.want)
		}
	}
}

func TestCertificateDNSNamesIncludeConfiguredDDNS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ddns.json")
	if err := os.WriteFile(path, []byte(`{"provider":"duckdns","domain":"r3pminisever","token":"must-not-leak"}`), 0600); err != nil {
		t.Fatal(err)
	}
	names := certificateDNSNamesFromDDNSFile(path, "R3P-Router")
	want := map[string]bool{"localhost": true, "R3P-Router": true, "r3pminisever.duckdns.org": true}
	if len(names) != len(want) {
		t.Fatalf("DNS names = %v, want exactly %v", names, want)
	}
	for _, name := range names {
		if !want[name] {
			t.Fatalf("unexpected DNS name %q in %v", name, names)
		}
	}

	missing := certificateDNSNamesFromDDNSFile(filepath.Join(t.TempDir(), "missing.json"), "R3P-Router")
	if len(missing) != 2 {
		t.Fatalf("missing DDNS config DNS names = %v, want localhost + hostname", missing)
	}
}
