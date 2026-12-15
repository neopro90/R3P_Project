package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const ddnsConfigPath = "/etc/r3p/ddns.json"

func generateSelfSignedCertificate(certPath, keyPath string) error {
	if certPath == "" || keyPath == "" || filepath.Clean(certPath) == filepath.Clean(keyPath) {
		return errors.New("certificate and key must use distinct non-empty paths")
	}

	_, certErr := os.Stat(certPath)
	_, keyErr := os.Stat(keyPath)
	switch {
	case certErr == nil && keyErr == nil:
		_, err := tls.LoadX509KeyPair(certPath, keyPath)
		return err
	case certErr == nil || keyErr == nil:
		return errors.New("only one TLS certificate/key file exists; refusing to replace partial credentials")
	case !errors.Is(certErr, os.ErrNotExist):
		return fmt.Errorf("inspect TLS certificate: %w", certErr)
	case !errors.Is(keyErr, os.ErrNotExist):
		return fmt.Errorf("inspect TLS private key: %w", keyErr)
	}

	if err := os.MkdirAll(filepath.Dir(certPath), 0700); err != nil {
		return fmt.Errorf("create certificate directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0700); err != nil {
		return fmt.Errorf("create private key directory: %w", err)
	}

	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate TLS private key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return fmt.Errorf("generate TLS certificate serial: %w", err)
	}
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "R3P-Router"
	}
	now := time.Now()
	notBefore := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	notAfter := time.Date(2036, time.January, 1, 0, 0, 0, 0, time.UTC)
	if !now.Before(notAfter) {
		notBefore = now.Add(-time.Hour)
		notAfter = now.AddDate(1, 0, 0)
	}
	ipSANs := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	seenIPs := map[string]struct{}{"127.0.0.1": {}, "::1": {}}
	if ifaces, ifErr := net.Interfaces(); ifErr == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 {
				continue
			}
			addrs, addrErr := iface.Addrs()
			if addrErr != nil {
				continue
			}
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() {
					continue
				}
				if v4 := ipNet.IP.To4(); v4 != nil {
					if _, exists := seenIPs[v4.String()]; !exists {
						seenIPs[v4.String()] = struct{}{}
						ipSANs = append(ipSANs, v4)
					}
				}
			}
		}
	}
	template := x509.Certificate{
		SerialNumber:          serialNumber,
		Subject:               pkix.Name{CommonName: hostname},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              certificateDNSNames(hostname),
		IPAddresses:           ipSANs,
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &privateKey.PublicKey, privateKey)
	if err != nil {
		return fmt.Errorf("create self-signed TLS certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return fmt.Errorf("encode TLS private key: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	if err := writeNewFile(certPath, certPEM, 0644); err != nil {
		return fmt.Errorf("write TLS certificate: %w", err)
	}
	if err := writeNewFile(keyPath, keyPEM, 0600); err != nil {
		_ = os.Remove(certPath)
		return fmt.Errorf("write TLS private key: %w", err)
	}
	if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
		_ = os.Remove(keyPath)
		_ = os.Remove(certPath)
		return fmt.Errorf("validate generated TLS key pair: %w", err)
	}
	return nil
}

// certificateDNSNames returns the DNS SANs for the management certificate.
// Besides localhost and the router hostname it includes the public DDNS name
// (when configured) so browsers reach the router through DuckDNS with a name
// match instead of an additional hostname-mismatch error.
func certificateDNSNames(hostname string) []string {
	return certificateDNSNamesFromDDNSFile(ddnsConfigPath, hostname)
}

func certificateDNSNamesFromDDNSFile(path, hostname string) []string {
	names := []string{"localhost"}
	if host := strings.TrimSpace(hostname); host != "" {
		names = append(names, host)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return names
	}
	var cfg struct {
		Provider string `json:"provider"`
		Domain   string `json:"domain"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return names
	}
	if host := certificateDDNSHostname(cfg.Provider, cfg.Domain); host != "" {
		for _, existing := range names {
			if strings.EqualFold(existing, host) {
				return names
			}
		}
		names = append(names, host)
	}
	return names
}

func certificateDDNSHostname(provider, domain string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	d := strings.ToLower(strings.TrimSpace(domain))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	d = strings.TrimSuffix(d, "/")
	d = strings.TrimSuffix(d, ".")
	if d == "" || strings.ContainsAny(d, "/ :?#[]@") {
		return ""
	}
	switch p {
	case "duckdns":
		d = strings.TrimSuffix(d, ".duckdns.org")
		if d == "" {
			return ""
		}
		host := d + ".duckdns.org"
		if isValidDNSHostname(host) {
			return host
		}
		return ""
	case "":
		return ""
	default:
		if strings.Contains(d, ".") && isValidDNSHostname(d) {
			return d
		}
		return ""
	}
}

func isValidDNSHostname(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for i, r := range label {
			isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
			isDigit := r >= '0' && r <= '9'
			if !isLetter && !isDigit && r != '-' {
				return false
			}
			if r == '-' && (i == 0 || i == len(label)-1) {
				return false
			}
		}
	}
	return true
}

func writeNewFile(path string, contents []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := file.Write(contents); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}
