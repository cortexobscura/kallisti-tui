//go:build !js

package session

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// transfers have a longer deadline than login and never follow redirects.
// transport errors may include signed links, so keep them out of the UI.
func (c *Chat) transfer(req *http.Request) (*http.Response, error) {
	client := sessionClient(c.account.client.Transport)
	client.Timeout = 2 * time.Minute
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("file transfer interrupted")
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("file transfer refused (HTTP %d)", resp.StatusCode)
	}
	return resp, nil
}

func localFile(filename string) (*os.Root, string, error) {
	dir, name := filepath.Split(filename)
	if dir == "" {
		dir = "."
	}
	if name == "" || name == "." || name == ".." {
		return nil, "", errors.New("enter a file path")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", errors.New("cannot open local directory")
	}
	return root, name, nil
}

func (c *Chat) Upload(ctx context.Context, token, filename string) (Upload, error) {
	root, name, err := localFile(filename)
	if err != nil {
		return Upload{}, err
	}
	defer func() { _ = root.Close() }()
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return Upload{}, errors.New("choose a regular file, no symlinks")
	}
	// a pipe substituted after lstat must not block the transfer.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Upload{}, errors.New("cannot open file")
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, before) {
		return Upload{}, errors.New("file changed while opening")
	}
	size := info.Size()
	if size <= 0 {
		return Upload{}, errors.New("cannot upload an empty file")
	}
	if size > c.Initial.UploadMax {
		return Upload{}, errors.New("upload limit is " + FormatSize(c.Initial.UploadMax))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.account.origin+"/api/upload", io.LimitReader(f, size))
	if err != nil || token == "" {
		return Upload{}, errors.New("invalid upload request")
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Filename", url.QueryEscape(name))
	req.Header.Set("X-Upload-Token", token)
	resp, err := c.transfer(req)
	if err != nil {
		return Upload{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	var u Upload
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || json.Unmarshal(data, &u) != nil || u.Key == "" || u.Name == "" || u.Size != size {
		return Upload{}, errors.New("invalid upload receipt")
	}
	return u, nil
}

// ReadAttachment streams a validated same-origin attachment to a caller-owned writer.
func (c *Chat) ReadAttachment(ctx context.Context, u Upload, dst io.Writer) error {
	link, err := url.ParseRequestURI(u.URL)
	if err != nil || link.IsAbs() || link.Host != "" || !strings.HasPrefix(link.Path, "/files/") || link.Path != path.Clean(link.Path) || strings.Contains(link.Path, "\\") || u.Size <= 0 {
		return errors.New("invalid attachment link or size")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.account.origin+u.URL, nil)
	if err != nil {
		return errors.New("invalid download request")
	}
	req.Header.Set("Authorization", "Bearer "+c.account.token)
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := c.transfer(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.ContentLength >= 0 && resp.ContentLength != u.Size {
		return errors.New("unexpected attachment size")
	}
	// require EOF at exactly the advertised length even on chunked responses.
	n, err := io.Copy(dst, io.LimitReader(resp.Body, u.Size))
	var extra [1]byte
	if err != nil || n != u.Size {
		return errors.New("incomplete download")
	}
	if _, err := io.ReadFull(resp.Body, extra[:]); err != io.EOF {
		return errors.New("unexpected attachment data")
	}
	return nil
}

func (c *Chat) Download(ctx context.Context, u Upload, filename string) error {
	root, name, err := localFile(filename)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		return errors.New("file exists or unavailable · choose another path")
	}
	// stage in the destination directory so publication stays on one filesystem.
	tmp := ".kallisti-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot create destination file")
	}
	defer func() {
		_ = f.Close()
		if tmp != "" {
			_ = root.Remove(tmp)
		}
	}()
	if err := c.ReadAttachment(ctx, u, f); err != nil {
		return err
	}
	if f.Close() != nil {
		return errors.New("cannot finish download")
	}
	if ctx.Err() != nil {
		return errors.New("download cancelled")
	}
	err = root.Link(tmp, name)
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrExist) {
		return errors.New("file exists · choose another path")
	}
	// some volumes reject links with EPERM. only an exclusive rename
	// can safely move the verified file if another writer races us.
	if ctx.Err() != nil {
		return errors.New("download cancelled")
	}
	if err := renameExclusive(root, tmp, name); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errors.New("file exists · choose another path")
		}
		return errors.New("cannot save safely · choose a writable directory supporting hard links or exclusive rename")
	}
	tmp = "" // the move consumed the temporary name
	return nil
}
