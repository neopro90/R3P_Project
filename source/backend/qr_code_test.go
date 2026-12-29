package main

import (
	"bytes"
	"image/png"
	"testing"
)

func TestEncodeQRCodePNG(t *testing.T) {
	conf := "[Interface]\nPrivateKey = oD9VMRCAA7xXMWSgKq0RlDqzB1z7kHpWzLnZcZOONG4=\nAddress = 10.0.0.2/32\nDNS = 1.1.1.1\n\n[Peer]\nPublicKey = hezeZgG6M99lId0Ma0u+V3tWFhN4Vn2gx8X+LpjT+Cg=\nAllowedIPs = 10.0.0.0/24, 192.168.1.0/24\nEndpoint = r3pminisever.duckdns.org:51820\nPersistentKeepalive = 25\n"
	pngBytes, err := encodeQRCodePNG(conf, 6)
	if err != nil {
		t.Fatalf("encodeQRCodePNG failed: %v", err)
	}
	if len(pngBytes) < 200 {
		t.Fatalf("unexpectedly small PNG: %d bytes", len(pngBytes))
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("decoded PNG invalid: %v", err)
	}
	b := img.Bounds()
	if b.Dx() <= 100 || b.Dx() != b.Dy() {
		t.Fatalf("unexpected QR dimensions: %dx%d", b.Dx(), b.Dy())
	}
}
