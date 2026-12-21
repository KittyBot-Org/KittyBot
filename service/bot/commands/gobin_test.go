package commands

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/disgoorg/disgo/discord"
)

func TestUploadToGobin(t *testing.T) {
	var names, filenames, contents []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/documents" {
			t.Errorf("got %s %s, want POST /documents", r.Method, r.URL.Path)
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Fatal(err)
		}
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			content, _ := io.ReadAll(part)
			names, filenames, contents = append(names, part.FormName()), append(filenames, part.FileName()), append(contents, string(content))
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"key":"abc123","version":1,"token":"t"}`)
	}))
	defer server.Close()

	link, err := uploadToGobin(context.Background(), server.URL, []gobinFile{
		{Name: "main.go", Content: []byte("package main")},
		{Name: "notes.txt", Content: []byte("hello")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if link != server.URL+"/abc123" {
		t.Errorf("got link %q", link)
	}
	if strings.Join(names, ",") != "file-0,file-1" || strings.Join(filenames, ",") != "main.go,notes.txt" || strings.Join(contents, ",") != "package main,hello" {
		t.Errorf("got parts %v %v %v", names, filenames, contents)
	}
}

func TestUploadToGobinError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"document too large","status":400}`)
	}))
	defer server.Close()
	if _, err := uploadToGobin(context.Background(), server.URL, []gobinFile{{Name: "a", Content: []byte("x")}}); err == nil || !strings.Contains(err.Error(), "document too large") {
		t.Errorf("got error %v, want gobin's message", err)
	}
}

func TestTextFiles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/text":
			_, _ = io.WriteString(w, "some text")
		case "/binary":
			_, _ = w.Write([]byte{0x00, 0xff, 0x10})
		}
	}))
	defer server.Close()
	image := "image/png"
	files, skipped := textFiles(context.Background(), []discord.Attachment{
		{Filename: "a.txt", URL: server.URL + "/text", Size: 9},
		{Filename: "b.bin", URL: server.URL + "/binary", Size: 3},
		{Filename: "c.png", URL: server.URL + "/text", Size: 9, ContentType: &image},
		{Filename: "d.log", URL: server.URL + "/text", Size: maxGobinFile + 1},
	})
	if len(files) != 1 || files[0].Name != "a.txt" || string(files[0].Content) != "some text" || skipped != 3 {
		t.Errorf("got %d files %+v, %d skipped; want only a.txt and 3 skipped", len(files), files, skipped)
	}
}
