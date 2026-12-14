// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package crypto

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestKeyringRotation(t *testing.T) {
	k1 := "k1:" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	k2 := "k2:" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("b", 32)))
	old, err := ParseKeyring(k1)
	if err != nil {
		t.Fatal(err)
	}
	enc := old.Encrypt("sk-secret")
	if strings.Contains(enc, "sk-secret") || !strings.HasPrefix(enc, "k1.") {
		t.Fatalf("bad ciphertext %q", enc)
	}
	rotated, _ := ParseKeyring(k2 + "," + k1)
	if got, err := rotated.Decrypt(enc); err != nil || got != "sk-secret" {
		t.Fatalf("old key must still decrypt: %q %v", got, err)
	}
	if !strings.HasPrefix(rotated.Encrypt("x"), "k2.") {
		t.Fatal("first key must encrypt")
	}
	only2, _ := ParseKeyring(k2)
	if _, err := only2.Decrypt(enc); err == nil {
		t.Fatal("dropped key must not decrypt")
	}
	if _, err := rotated.Decrypt("k1." + enc[3:len(enc)-2] + "AA"); err == nil {
		t.Fatal("tampered ciphertext must fail")
	}
	for _, bad := range []string{"", "k1:short", "k1", "bad id:" + k1[3:], k1 + "," + k1} {
		if _, err := ParseKeyring(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
