// r3p-release-sign is an offline Ed25519 signing helper for R3P release artifacts.
// Private keys are intentionally kept outside the repository (see build/keys/, ignored).
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		if len(os.Args) != 4 {
			usage()
		}
		err = keygen(os.Args[2], os.Args[3])
	case "sign":
		if len(os.Args) < 4 {
			usage()
		}
		err = signFiles(os.Args[2], os.Args[3:])
	case "verify":
		if len(os.Args) != 5 {
			usage()
		}
		err = verifyFile(os.Args[2], os.Args[3], os.Args[4])
	case "pubkey":
		if len(os.Args) != 3 {
			usage()
		}
		var priv ed25519.PrivateKey
		priv, err = readPrivateKey(os.Args[2])
		if err == nil {
			fmt.Println(hex.EncodeToString(priv.Public().(ed25519.PublicKey)))
		}
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage:")
	fmt.Fprintln(os.Stderr, "  r3p-release-sign keygen <private-key> <public-key>")
	fmt.Fprintln(os.Stderr, "  r3p-release-sign sign <private-key> <file> [file...]")
	fmt.Fprintln(os.Stderr, "  r3p-release-sign verify <public-key> <file> <signature-file>")
	fmt.Fprintln(os.Stderr, "  r3p-release-sign pubkey <private-key>")
	os.Exit(2)
}

func keygen(privPath, pubPath string) error {
	if _, err := os.Stat(privPath); err == nil {
		return fmt.Errorf("refusing to overwrite existing private key %s", privPath)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err := os.WriteFile(privPath, []byte(hex.EncodeToString(priv.Seed())+"\n"), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)+"\n"), 0644); err != nil {
		return err
	}
	return nil
}

func readPrivateKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("decode private key: %w", err)
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("private key seed must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func readPublicKey(path string) (ed25519.PublicKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pub, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	if len(pub) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key must be %d bytes, got %d", ed25519.PublicKeySize, len(pub))
	}
	return ed25519.PublicKey(pub), nil
}

func signFiles(privPath string, files []string) error {
	priv, err := readPrivateKey(privPath)
	if err != nil {
		return err
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		sig := ed25519.Sign(priv, data)
		if err := os.WriteFile(file+".sig", []byte(hex.EncodeToString(sig)+"\n"), 0644); err != nil {
			return err
		}
		fmt.Printf("signed %s (%d bytes)\n", file+".sig", len(sig))
	}
	return nil
}

func verifyFile(pubPath, file, sigPath string) error {
	pub, err := readPublicKey(pubPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	rawSig, err := os.ReadFile(sigPath)
	if err != nil {
		return err
	}
	sig, err := hex.DecodeString(strings.TrimSpace(string(rawSig)))
	if err != nil {
		return fmt.Errorf("decode signature: %w", err)
	}
	if !ed25519.Verify(pub, data, sig) {
		return errors.New("signature verification failed")
	}
	return nil
}
