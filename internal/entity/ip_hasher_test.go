package entity

import (
	"encoding/hex"
	"testing"
)

func TestIPHasherHash(t *testing.T) {
	// Computed independently: printf %s 192.0.2.1 | openssl dgst -sha256 -hmac key
	const want = "0d01cd1f8c54f86cc05c8f0c75925c3a9692a6c6667092c922f2b1a6c15e4769"
	if got := hex.EncodeToString(NewIPHasher([]byte("key")).Hash("192.0.2.1")); got != want {
		t.Errorf("Hash = %s, want %s", got, want)
	}
}

func TestIPHasherHashDependsOnKeyAndIP(t *testing.T) {
	base := string(NewIPHasher([]byte("key")).Hash("192.0.2.1"))
	if string(NewIPHasher([]byte("key")).Hash("192.0.2.1")) != base {
		t.Error("the same key and IP gave different hashes")
	}
	if string(NewIPHasher([]byte("other")).Hash("192.0.2.1")) == base {
		t.Error("different keys gave the same hash")
	}
	if string(NewIPHasher([]byte("key")).Hash("192.0.2.2")) == base {
		t.Error("different IPs gave the same hash")
	}
}

func TestIPHasherWithoutKey(t *testing.T) {
	var missing *IPHasher
	for name, hasher := range map[string]*IPHasher{
		"nil hasher": missing,
		"nil key":    NewIPHasher(nil),
		"empty key":  NewIPHasher([]byte{}),
	} {
		t.Run(name, func(t *testing.T) {
			if got := hasher.Hash("192.0.2.1"); got != nil {
				t.Errorf("Hash = %x, want nil", got)
			}
		})
	}
}
