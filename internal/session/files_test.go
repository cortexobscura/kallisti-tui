package session

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func transferChat(t *testing.T, h http.HandlerFunc) *Chat {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return &Chat{account: &Session{origin: srv.URL, token: "private", client: srv.Client()}, Initial: Event{UploadMax: 5}}
}

func TestAttachmentRoundTrip(t *testing.T) {
	const link = "/files/abc/report%20%2B.txt?signature=secret%3D"
	c := transferChat(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "POST":
			body, err := io.ReadAll(r.Body)
			name, _ := url.QueryUnescape(r.Header.Get("X-Filename"))
			if err != nil || string(body) != "hello" || r.ContentLength != 5 || name != "report +.txt" || r.RequestURI != "/api/upload" || r.Header.Get("X-Upload-Token") != "one-use" || r.Header.Get("Authorization") != "" {
				t.Error("bad upload request")
			}
			_, _ = fmt.Fprintf(w, `{"key":"abc","name":"renamed.txt","size":5,"url":%q}`, link)
		case "GET":
			if r.RequestURI != link || r.Header.Get("Authorization") != "Bearer private" {
				t.Error("bad download request")
			}
			_, _ = fmt.Fprint(w, "hello")
		default:
			t.Error("unexpected method")
		}
	})
	dir := t.TempDir()
	filename := filepath.Join(dir, "report +.txt")
	if err := os.WriteFile(filename, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	u, err := c.Upload(t.Context(), "one-use", filename)
	if err != nil || u.Name != "renamed.txt" || u.Key != "abc" {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "copy")
	if err := c.Download(t.Context(), u, dst); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dst)
	if err != nil || string(data) != "hello" {
		t.Fatal("wrong download")
	}
	info, err := os.Stat(dst)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("insecure saved file")
	}
}

func TestFileValidationBeforeTransfer(t *testing.T) {
	c := transferChat(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected transfer") })
	dir := t.TempDir()
	src := filepath.Join(dir, "original")
	if err := os.WriteFile(src, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{src, dir, empty, link} {
		if _, err := c.Upload(t.Context(), "token", file); err == nil {
			t.Error("invalid file accepted")
		}
	}
	u := Upload{Size: 7, URL: "/files/key/name"}
	for _, file := range []string{src, link} {
		if err := c.Download(t.Context(), u, file); err == nil {
			t.Error("replaced existing file")
		}
	}
	data, err := os.ReadFile(src)
	if err != nil || string(data) != "keep me" {
		t.Fatal("overwritten file")
	}
	for _, raw := range []string{"https://other/files/k/f", "//other/files/k/f", "/api/me", "/files/%2e%2e/secret", "/files/../api/me", "/files//x", "/files/%5cfoo"} {
		u.URL = raw
		if err := c.Download(t.Context(), u, filepath.Join(dir, "new")); err == nil {
			t.Error("unsafe URL accepted")
		}
	}
}

func TestTransferRefusals(t *testing.T) {
	c := transferChat(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files/short", "/files/long":
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			_, _ = fmt.Fprint(w, strings.TrimPrefix(r.URL.Path, "/files/"))
		case "/files/missing":
			http.Error(w, "secret", http.StatusNotFound)
		case "/files/redirect", "/api/upload":
			http.Redirect(w, r, "/secret", http.StatusTemporaryRedirect)
		default:
			t.Error("followed redirect")
		}
	})
	dir := t.TempDir()
	dst := filepath.Join(dir, "copy")
	for _, name := range []string{"short", "long", "missing", "redirect"} {
		size := int64(3)
		if name == "short" {
			size = 7
		}
		err := c.Download(t.Context(), Upload{Size: size, URL: "/files/" + name + "?token=secret"}, dst)
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("unsafe response for %s", name)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatal("partial file left behind")
		}
	}
	if err := os.WriteFile(dst, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Upload(t.Context(), "secret", dst); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("unsafe upload response")
	}
}

func TestDownloadRace(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "copy")
	c := transferChat(t, func(w http.ResponseWriter, r *http.Request) {
		if err := os.WriteFile(dst, []byte("keep"), 0600); err != nil {
			t.Error(err)
		}
		_, _ = fmt.Fprint(w, "hello")
	})
	if err := c.Download(t.Context(), Upload{URL: "/files/abc/test", Size: 5}, dst); err == nil {
		t.Fatal("overwrote concurrent save")
	}
	data, err := os.ReadFile(dst)
	if err != nil || string(data) != "keep" {
		t.Fatal("concurrent file lost")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("temporary file left behind")
	}
}

func TestDownloadCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	c := transferChat(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "hi")
		w.(http.Flusher).Flush()
		cancel()
	})
	if err := c.Download(ctx, Upload{URL: "/files/abc/test", Size: 5}, filepath.Join(dir, "copy")); err == nil {
		t.Fatal("cancelled download succeeded")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("cancelled download left files behind")
	}
}
