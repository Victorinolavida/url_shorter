package entity

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
)

func TestGenerateRandomKey(t *testing.T) {
	valid := regexp.MustCompile(`^[A-Za-z0-9]{7}$`)
	seen := make(map[string]bool)
	for range 1000 {
		key, err := GenerateRandomKey()
		if err != nil {
			t.Fatal(err)
		}
		if !valid.MatchString(key) {
			t.Fatalf("key %q is not 7 alphanumeric characters", key)
		}
		if seen[key] {
			t.Fatalf("key %q was generated twice", key)
		}
		seen[key] = true
	}
}

func TestRandomKeyLength(t *testing.T) {
	for _, length := range []int{0, 1, 7, 32} {
		key, err := RandomKey(length)
		if err != nil {
			t.Fatalf("RandomKey(%d) error = %v", length, err)
		}
		if len(key) != length {
			t.Errorf("RandomKey(%d) = %q, which has length %d", length, key, len(key))
		}
	}
}

func TestRandomKeyFrom(t *testing.T) {
	allBytes := string(rune(0)) + strings.Repeat("x", 254) + "z" // 256 characters
	tests := []struct {
		name   string
		random []byte
		length int
		chars  string
		want   string
	}{
		{"maps bytes to characters", []byte{0, 1, 2}, 3, "abc", "abc"},
		{"wraps around the alphabet", []byte{3, 4, 5}, 3, "abc", "abc"},
		{"first and last of the real alphabet", []byte{0, 61, 62}, 3, alphabet, "a9a"},
		// 256 is not a multiple of 3, so 255 would favor "a" and must be skipped.
		{"skips biased bytes and reads more", []byte{255, 0, 1, 254, 0, 0}, 3, "abc", "abc"},
		{"keeps reading after a fully skipped read", []byte{255, 255, 1, 2}, 2, "abc", "bc"},
		// 62*4 = 248 is the first byte rejected for the real alphabet.
		{"real alphabet limit", []byte{247, 248, 1, 0}, 2, alphabet, "9b"},
		{"single character alphabet", []byte{0, 255}, 2, "a", "aa"},
		{"largest alphabet uses every byte", []byte{0, 255}, 2, allBytes, "\x00z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := randomKeyFrom(bytes.NewReader(tt.random), tt.length, tt.chars)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("key = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRandomKeyFromInvalidArguments(t *testing.T) {
	tests := []struct {
		name   string
		length int
		chars  string
	}{
		{"negative length", -1, alphabet},
		{"empty alphabet", 7, ""},
		{"alphabet over 256 characters", 7, strings.Repeat("a", 257)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := randomKeyFrom(bytes.NewReader(make([]byte, 64)), tt.length, tt.chars)
			if err == nil {
				t.Fatalf("key = %q, want an error", got)
			}
		})
	}
}

func TestRandomKeyFromReaderErrors(t *testing.T) {
	tests := []struct {
		name   string
		random []byte
		want   error
	}{
		{"no random bytes", nil, io.EOF},
		{"too few random bytes", []byte{0, 1}, io.ErrUnexpectedEOF},
		{"runs out after a skipped byte", []byte{0, 1, 255}, io.EOF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := randomKeyFrom(bytes.NewReader(tt.random), 3, "abc")
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if got != "" {
				t.Errorf("key = %q, want no partial key on error", got)
			}
		})
	}
}
