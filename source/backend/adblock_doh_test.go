package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteAdblockDnsmasqConfigAndDoHValidation(t *testing.T) {
	dir := t.TempDir()
	confPath := filepath.Join(dir, "r3p-adblock.conf")

	domains := []string{"ads.example.com", "tracker.test.net"}
	if err := writeAdblockDnsmasqConfig(confPath, domains, "zero_ip", true); err != nil {
		t.Fatalf("writeAdblockDnsmasqConfig zero_ip failed: %v", err)
	}
	b, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("read written conf: %v", err)
	}
	text := string(b)
	if !strings.Contains(text, "address=/ads.example.com/0.0.0.0") || !strings.Contains(text, "address=/ads.example.com/::") {
		t.Fatalf("expected IPv4/IPv6 block lines in conf, got:\n%s", text)
	}
	if !strings.Contains(text, "forcesafesearch.google.com") {
		t.Fatalf("expected SafeSearch rules in conf")
	}

	if err := writeAdblockDnsmasqConfig(confPath, domains, "nxdomain", false); err != nil {
		t.Fatalf("writeAdblockDnsmasqConfig nxdomain failed: %v", err)
	}
	b2, _ := os.ReadFile(confPath)
	if !strings.Contains(string(b2), "server=/tracker.test.net/") {
		t.Fatalf("expected nxdomain server=/.../ line, got:\n%s", string(b2))
	}

	// DoH upstream validation
	if err := validateDoHUpstreamURL("https://cloudflare-dns.com/dns-query"); err != nil {
		t.Fatalf("expected cloudflare DoH to pass: %v", err)
	}
	if err := validateDoHUpstreamURL("http://cloudflare-dns.com/dns-query"); err == nil {
		t.Fatalf("expected non-HTTPS DoH URL to fail")
	}
	if err := validateDoHUpstreamURL("https://192.168.2.1/dns-query"); err == nil {
		t.Fatalf("expected private IP DoH URL to fail SSRF validation")
	}
}

func TestDoHConcurrencyLimit(t *testing.T) {
	for i := 0; i < maxDoHConcurrent; i++ {
		if !tryAcquireDoHSlot() {
			t.Fatalf("expected DoH slot %d to be available", i)
		}
	}
	if tryAcquireDoHSlot() {
		t.Fatal("DoH concurrency limit must reject work beyond maxDoHConcurrent")
	}
	for i := 0; i < maxDoHConcurrent; i++ {
		releaseDoHSlot()
	}
	if !tryAcquireDoHSlot() {
		t.Fatal("DoH slot should be reusable after release")
	}
	releaseDoHSlot()
}
