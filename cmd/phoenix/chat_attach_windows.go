package main

// Files attached in the agent panel go straight into the file library; the message that follows
// names them by library path.
//
// UI → Go:  g attach <id> <name> <seq> <last 0|1> <base64>   g attach-cancel <id>
// Go → UI:  chat-attachments.result {id, path | error}

import (
	"bytes"
	"encoding/base64"
	"errors"

	"phoenix/internal/library"
)

const attachDir = "attachments"

// attachUploads holds half-received files. UI thread only.
var attachUploads = map[string]*bytes.Buffer{}

// addAttachChunk collects one chunk and returns the whole file once the last has arrived.
func addAttachChunk(id, seq string, last bool, b64 string) (data []byte, done bool, err error) {
	buf := attachUploads[id]
	if seq == "0" {
		buf = &bytes.Buffer{}
		attachUploads[id] = buf
	}
	if buf == nil {
		return nil, false, errors.New("the upload was interrupted")
	}
	chunk, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || buf.Len()+len(chunk) > library.MaxFile {
		delete(attachUploads, id)
		return nil, false, errors.New("too large or damaged")
	}
	buf.Write(chunk)
	if !last {
		return nil, false, nil
	}
	delete(attachUploads, id)
	return buf.Bytes(), true, nil
}

func handleAttach(f []string) { // g attach id name seq last base64
	if len(f) < 7 {
		return
	}
	id, name := f[2], f[3]
	reply := func(path, problem string) {
		post("u" + fs + "chat-attachments" + fs + "result" + fs + jsonString(map[string]string{"id": id, "path": path, "error": problem}))
	}
	data, done, err := addAttachChunk(id, f[4], f[5] == "1", f[6])
	if err != nil {
		reply("", name+": "+err.Error())
		return
	}
	if !done {
		return
	}
	lib, err := openLibrary()
	if err != nil {
		reply("", "The file library could not be opened")
		return
	}
	saved, err := lib.Put(attachDir, name, data, "user", "")
	if err != nil {
		logf("attach: %v", err)
		reply("", err.Error())
		return
	}
	reply(saved, "")
	pushFiles("", false, "", nil) // an open Files view shows it at once
}
