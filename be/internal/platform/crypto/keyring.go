// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Keyring encrypts app secrets (AI provider keys, later OAuth tokens and
// bank details) with rotatable keys. APP_ENCRYPTION_KEYS is "id:base64,...":
// the first key encrypts, every key decrypts, so rotating means prepending a
// new key and re-saving the secrets before dropping the old one.
type Keyring struct {
	active string
	keys   map[string]cipher.AEAD
}

var keyID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,16}$`)

func ParseKeyring(spec string) (*Keyring, error) {
	k := &Keyring{keys: map[string]cipher.AEAD{}}
	for _, item := range strings.Split(spec, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		id, b64, ok := strings.Cut(item, ":")
		raw, err := base64.StdEncoding.DecodeString(b64)
		if !ok || !keyID.MatchString(id) || err != nil || len(raw) != 32 {
			return nil, fmt.Errorf("APP_ENCRYPTION_KEYS: %q must be id:base64 of 32 bytes", id)
		}
		if _, dup := k.keys[id]; dup {
			return nil, fmt.Errorf("APP_ENCRYPTION_KEYS: duplicate id %q", id)
		}
		block, _ := aes.NewCipher(raw)
		aead, _ := cipher.NewGCM(block)
		k.keys[id] = aead
		if k.active == "" {
			k.active = id
		}
	}
	if k.active == "" {
		return nil, errors.New("APP_ENCRYPTION_KEYS is empty")
	}
	return k, nil
}

// Encrypt returns "id.base64url(nonce|ciphertext)".
func (k *Keyring) Encrypt(plain string) string {
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	sealed := k.keys[k.active].Seal(nonce, nonce, []byte(plain), []byte(k.active))
	return k.active + "." + base64.RawURLEncoding.EncodeToString(sealed)
}

func (k *Keyring) Decrypt(enc string) (string, error) {
	id, b64, _ := strings.Cut(enc, ".")
	aead, ok := k.keys[id]
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if !ok || err != nil || len(raw) < 12+16 {
		return "", errors.New("crypto: unknown key or bad ciphertext")
	}
	out, err := aead.Open(nil, raw[:12], raw[12:], []byte(id))
	return string(out), err
}
