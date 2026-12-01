package main

import (
	"encoding/base64"
	"testing"
)

func TestAddAttachChunk(t *testing.T) {
	enc := base64.StdEncoding.EncodeToString
	if _, done, err := addAttachChunk("x", "0", false, enc([]byte("hel"))); done || err != nil {
		t.Fatal(done, err)
	}
	data, done, err := addAttachChunk("x", "1", true, enc([]byte("lo")))
	if !done || err != nil || string(data) != "hello" {
		t.Fatal(string(data), done, err)
	}
	// A later chunk with no start must not become a truncated file.
	if _, done, err := addAttachChunk("y", "1", true, enc([]byte("lo"))); done || err == nil {
		t.Fatal("accepted a headless upload")
	}
	if _, _, err := addAttachChunk("z", "0", true, "!!"); err == nil {
		t.Fatal("accepted bad data")
	}
	if len(attachUploads) != 0 {
		t.Fatal("buffers left behind")
	}
}
