package crypto

import (
	"strings"
	"testing"
)

func TestSecret(t *testing.T) {
	key := make([]byte, 32)
	a, e := Seal(key, "sensitive")
	b, _ := Seal(key, "sensitive")
	if e != nil || a == b || !strings.HasPrefix(a, "enc:v1:") || strings.Contains(a, "sensitive") {
		t.Fatal("ciphertext")
	}
	if v, e := Open(key, a); v != "sensitive" || e != nil {
		t.Fatal(e)
	}
	key[0]++
	for _, s := range []string{a, "plain", "enc:v1:AA=="} {
		if _, e := Open(key, s); e == nil {
			t.Fatal("invalid secret accepted")
		}
	}
	if Mask("123:abcdefgh") != "123:***efgh" || strings.Contains(Mask("123:xyz"), "xyz") || Hash("abc") != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatal("mask/hash")
	}
}
