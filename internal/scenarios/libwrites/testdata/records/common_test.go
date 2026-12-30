package app

import (
	"bytes"
	"context"
	"crypto/aes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/cespare/xxhash/v2"
	"go.kenn.io/go2tla"
)

// message holds bytes that a call sends, hashes or checks.
type message struct {
	same    bool
	payload []byte
}

func written() *message { return &message{payload: []byte("0123456789abcdef")} }

func sameIn(m *message) bool    { return !modelcheck.Done("a") || m.same }
func changedIn(m *message) bool { return !modelcheck.Done("a") || !m.same }

// Calls of the libraries people use most only read the bytes they are given.
func TestCommonCallsThatReadBytes(t *testing.T) {
	const url = "http://a.example"
	for name, run := range map[string]func(*message){
		"request": func(m *message) {
			_, _ = http.NewRequest("POST", url, bytes.NewReader(m.payload))
			m.same = m.payload[0] == '0'
		},
		"request with": func(m *message) {
			_, _ = http.NewRequestWithContext(context.Background(), "POST", url, bytes.NewReader(m.payload))
			m.same = m.payload[0] == '0'
		},
		"valid": func(m *message) { _ = json.Valid(m.payload); m.same = m.payload[0] == '0' },
		"indent": func(m *message) {
			var to bytes.Buffer
			_ = json.Indent(&to, m.payload, "", " ")
			m.same = m.payload[0] == '0'
		},
		"compact": func(m *message) { var to bytes.Buffer; _ = json.Compact(&to, m.payload); m.same = m.payload[0] == '0' },
		"sniff":   func(m *message) { _ = http.DetectContentType(m.payload); m.same = m.payload[0] == '0' },
		"cipher":  func(m *message) { _, _ = aes.NewCipher(m.payload); m.same = m.payload[0] == '0' },
		"hash":    func(m *message) { _ = xxhash.Sum64(m.payload); m.same = m.payload[0] == '0' },
	} {
		t.Run(name, func(t *testing.T) {
			m := written()
			if run(m); !m.same {
				t.Fatal("Go changed the bytes")
			}
			reads(t, written, run, sameIn, changedIn)
		})
	}
}

// Calls beside them that write the bytes, one through a buffer made before.
func TestCommonCallsThatWriteBytes(t *testing.T) {
	for name, run := range map[string]func(*message){
		"print": func(m *message) {
			to := bytes.NewBuffer(m.payload[:0])
			_, _ = fmt.Fprint(to, "x")
			m.same = m.payload[0] == '0'
		},
		"indent": func(m *message) {
			_ = json.Indent(bytes.NewBuffer(m.payload[:0]), []byte("[1]"), "", " ")
			m.same = m.payload[0] == '0'
		},
		"decode": func(m *message) {
			_, _ = base64.StdEncoding.Decode(m.payload, []byte("eHh4"))
			m.same = m.payload[0] == '0'
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := written()
			if run(m); m.same {
				t.Fatal("Go did not change the bytes")
			}
			for _, follow := range modes {
				if err := scenario(follow, written, run, sameIn).Check(t.Context(), ""); err == nil {
					t.Fatalf("following %v: the check proved what Go does not do", follow)
				}
			}
		})
	}
}
