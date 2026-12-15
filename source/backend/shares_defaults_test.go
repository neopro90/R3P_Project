package main

import "testing"

func TestFactoryNASSharesExposeNothingByDefault(t *testing.T) {
	shares := factoryNASShares()
	if len(shares) != 0 {
		t.Fatalf("fresh install must not publish SMB shares, got %+v", shares)
	}
}
