//go:build unix

package inbox

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
	"golang.org/x/sys/unix"
)

type fetch func(context.Context, io.Writer) error

func (f fetch) ReadAttachment(ctx context.Context, _ session.Upload, w io.Writer) error {
	return f(ctx, w)
}

func serve(data string) fetch {
	return func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, data)
		return err
	}
}

// fakeDesktop replaces both openers with a script, so that no test can open a
// real window. it returns the temporary directory and the log of the openers.
func fakeDesktop(t *testing.T, script string) (string, string) {
	t.Helper()
	for _, name := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		t.Setenv(name, "")
	}
	t.Setenv("DISPLAY", ":0")
	bin, tmp := t.TempDir(), t.TempDir()
	log := filepath.Join(bin, "log")
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("TMPDIR", tmp)
	t.Setenv("OPENER_LOG", log)
	return tmp, log
}

const recordArguments = `echo noise; echo noise >&2; printf '%s\n' "$#" "$@" > "$OPENER_LOG"`

func noDesktop(t *testing.T) {
	t.Helper()
	fakeDesktop(t, recordArguments)
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("SSH_CONNECTION", "remote")
}

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// one mpeg 1 layer three frame at 128 kbit/s and 44100 hz.
var mp3 = "\xff\xfb\x90\x00" + strings.Repeat("\x00", 413)

func id3(size int) string {
	return "ID3\x04\x00\x00\x00\x00" + string([]byte{byte(size >> 7), byte(size & 0x7f)}) + strings.Repeat("\x01", size)
}

var samples = map[string]struct{ data, extension string }{
	"image/jpeg": {"\xff\xd8\xff\xe0 picture", ".jpg"},
	"image/png":  {"\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR picture", ".png"},
	"image/gif":  {"GIF89a picture", ".gif"},
	"audio/mpeg": {id3(300) + mp3 + mp3, ".mp3"},
	"audio/mp4":  {"\x00\x00\x00\x20ftypM4A \x00\x00\x02\x00 song", ".m4a"},
	"audio/ogg":  {"OggS\x00 song", ".ogg"},
	"audio/wav":  {"RIFF\x24\x00\x00\x00WAVEfmt song", ".wav"},
	"audio/flac": {"fLaC song", ".flac"},
	"video/mp4":  {"\x00\x00\x00\x20ftypisom\x00\x00\x02\x00 video", ".mp4"},
	"video/webm": {"\x1a\x45\xdf\xa3\x9f\x42\x82\x84webm video", ".webm"},
}

func TestOpenListedTypes(t *testing.T) {
	if len(samples) != len(mediaFormats) {
		t.Fatal("a listed type has no sample")
	}
	tmp, log := fakeDesktop(t, recordArguments)
	folder := &mediaFolder{}
	defer folder.close()
	for mime, sample := range samples {
		t.Run(mime, func(t *testing.T) {
			var result mediaResult
			u := session.Upload{Type: mime, Name: "--secret name.app", URL: "/files/secret?token=secret", Size: int64(len(sample.data))}
			if err := result.open(t.Context(), serve(sample.data), folder, u); err != nil {
				t.Fatal(err)
			}
			if err := <-result.opened; err != nil || !strings.Contains(result.status, "Opened") {
				t.Fatal(err, result.status)
			}
			record, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			path, one := strings.CutPrefix(strings.TrimSuffix(string(record), "\n"), "1\n")
			if !one || filepath.Dir(filepath.Dir(path)) != tmp || filepath.Ext(path) != sample.extension || strings.Contains(path, "secret") {
				t.Fatalf("wrong arguments %q", record)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != sample.data {
				t.Fatal("wrong contents", err)
			}
			for name, want := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700 | os.ModeDir} {
				if info, err := os.Lstat(name); err != nil || info.Mode() != want {
					t.Fatal("not private", info, err)
				}
			}
		})
	}
}

func TestOpenChecksContent(t *testing.T) {
	tmp, log := fakeDesktop(t, recordArguments)
	folder := &mediaFolder{}
	defer folder.close()
	html := "\n\n<!DOCTYPE html><html><script>"
	bad := []string{
		"#EXTM3U\n#EXT-X-STREAM-INF\nhttps://example.org/",
		"[playlist]\nFile1=https://example.org/",
		"<!DOCTYPE html><script>",
		"<!--ftypisom--><html><script>",
		"\xff\xfe<\x00h\x00t\x00m\x00l\x00>\x00",
		"<svg xmlns=\"http://www.w3.org/2000/svg\">",
		"#!/bin/sh\necho",
		"ID3 is not a tag",
		"x",
		// short signatures before a document. file(1) reports the document.
		"\xff\xe4\x0a\x0a" + html,
		"\xff\xe4\x0a\x0a%PDF-1.4\n",
		"\xff\xfb\x90\x00" + html + strings.Repeat(" ", 1000),
		id3(300) + "%PDF-1.4\n" + mp3 + mp3,
		id3(300) + html + mp3 + mp3,
		"\x89PNG\r\n\x1a\n" + html,
		"\x1a\x45\xdf\xa3webm" + html,
		"\x1a\x45\xdf\xa3\x9f\x42\x82\x88matroska",
		"\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic",
		"\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00mif1heic",
		"\x00\x00\x00\x18ftypavif\x00\x00\x00\x00avifmif1",
		"\x00\x00\x00\x14ftypqt  \x00\x00\x02\x00qt  ",
	}
	for mime := range mediaFormats {
		contents := slices.Clone(bad)
		for _, sample := range samples {
			if samples[mime].data[4:8] != sample.data[4:8] {
				contents = append(contents, sample.data)
			}
		}
		for _, data := range contents {
			var result mediaResult
			err := result.open(t.Context(), serve(data), folder, session.Upload{Type: mime, Size: int64(len(data))})
			if err == nil || !strings.Contains(err.Error(), "does not match") {
				t.Errorf("%s accepted %q: %v", mime, data[:min(len(data), 40)], err)
			}
		}
	}
	if _, err := os.Stat(log); !errors.Is(err, os.ErrNotExist) || len(leftovers(t, tmp)) != 0 {
		t.Fatal("refused content was opened or kept")
	}
}

func TestTypeCheck(t *testing.T) {
	// a file that is right in every other way, so only the far signature refuses it.
	for mime, sample := range samples {
		data := sample.data
		if mime == "audio/mpeg" {
			data = mp3 + mp3
		}
		for _, far := range []struct {
			offset int
			mark   string
		}{{257, "ustar"}, {32769, "CD001"}} {
			b := []byte(data + strings.Repeat("\x00", 40000-len(data)))
			if !matchesType(mime, bytes.NewReader(b)) {
				t.Errorf("%s refused a valid file", mime)
			}
			copy(b[far.offset:], far.mark)
			if matchesType(mime, bytes.NewReader(b)) {
				t.Errorf("%s accepted %s", mime, far.mark)
			}
		}
	}

	frame := func(header string, size int) string { return header + strings.Repeat("\x55", size-4) }
	for _, valid := range []string{
		mp3 + mp3,
		id3(300) + mp3 + mp3,
		id3(300) + id3(200) + mp3 + mp3,
		id3(300) + strings.Repeat("\x00", 2000) + mp3 + mp3,
		// a padded frame, mpeg 2, mpeg 2.5 and layer two.
		frame("\xff\xfb\x92\x00", 418) + mp3,
		frame("\xff\xf3\x80\x00", 208) + "\xff\xf3\x80\x00",
		frame("\xff\xe3\x80\x00", 417) + "\xff\xe3\x80\x00",
		frame("\xff\xfd\x80\x00", 417) + "\xff\xfd\x80\x00",
	} {
		if !matchesType("audio/mpeg", strings.NewReader(valid)) {
			t.Errorf("refused mp3 %q", valid[:4])
		}
	}
	for name, header := range map[string]string{
		"reserved version": "\xff\xeb\x90\x00", "layer one": "\xff\xff\x90\x00", "reserved layer": "\xff\xf9\x90\x00",
		"mpeg 2.5 layer two": "\xff\xe5\x90\x00", "free bitrate": "\xff\xfb\x00\x00", "bad bitrate": "\xff\xfb\xf0\x00",
		"bad sample rate": "\xff\xfb\x9c\x00", "bad emphasis": "\xff\xfb\x90\x02",
	} {
		if mp3Frame([]byte(header)) != 0 {
			t.Error("accepted", name)
		}
	}
	for name, data := range map[string]string{
		"one frame": mp3, "wrong offset": mp3 + "\x00" + mp3, "other sample rate": mp3 + "\xff\xfb\x94\x00", "other layer": mp3 + "\xff\xfd\x90\x00",
	} {
		if matchesType("audio/mpeg", strings.NewReader(data)) {
			t.Error("accepted", name)
		}
	}

	for _, brand := range []struct {
		name         string
		audio, video bool
	}{{"M4A ", true, false}, {"M4V ", false, true}, {"isom", true, true}, {"mp42", true, true}, {"3gp4", true, true}, {"qt  ", false, false}, {"heic", false, false}, {"heix", false, false}, {"mif1", false, false}, {"msf1", false, false}, {"avif", false, false}, {"crx ", false, false}} {
		data := "\x00\x00\x00\x18ftyp" + brand.name + "\x00\x00\x02\x00isommp42"
		if matchesType("audio/mp4", strings.NewReader(data)) != brand.audio || matchesType("video/mp4", strings.NewReader(data)) != brand.video {
			t.Errorf("wrong answer for brand %q", brand.name)
		}
	}
}

func TestOpenRefusesBeforeFetch(t *testing.T) {
	fakeDesktop(t, recordArguments)
	never := fetch(func(context.Context, io.Writer) error { t.Error("unexpected fetch"); return nil })
	for _, u := range []session.Upload{
		{Type: "image/svg+xml"}, {Type: "image/webp"}, {Type: "audio/x-mpegurl"}, {Type: "video/quicktime"}, {Type: "audio/wav --option"},
		{Type: "audio/wav", Size: 256<<20 + 1}, {Type: "video/mp4", Size: 256<<20 + 1}, {Type: "image/png", Size: 16<<20 + 1}, {Size: 256<<10 + 1},
	} {
		var result mediaResult
		if err := result.open(t.Context(), never, &mediaFolder{}, u); err == nil {
			t.Error("accepted", u.Type, u.Size)
		}
	}
	t.Setenv("PATH", t.TempDir())
	var result mediaResult
	if err := result.open(t.Context(), never, &mediaFolder{}, session.Upload{Type: "audio/wav"}); err == nil || !strings.Contains(err.Error(), "cannot find") || !strings.Contains(err.Error(), "press s") {
		t.Fatal(err)
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := result.open(t.Context(), serve(picture.String()), &mediaFolder{}, session.Upload{Type: "image/png"}); err != nil || result.picture == nil || result.opened != nil {
		t.Fatal("no terminal preview without the opener", err)
	}
}

func TestNoDesktop(t *testing.T) {
	noDesktop(t)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var result mediaResult
	if err := result.open(t.Context(), serve(picture.String()), nil, session.Upload{Type: "image/png"}); err != nil || result.picture == nil || result.opened != nil {
		t.Fatal("no terminal preview", err)
	}
	for _, mime := range []string{"audio/wav", "video/webm"} {
		m := fileFixture(t)
		key(m, "esc")
		m.active.messages[m.active.selected].Uploads = []session.Upload{{Name: "clip", Type: mime}}
		key(m, "o")
		m.Update(key(m, "enter")())
		if s := m.render(); !strings.Contains(s, "no desktop on the TUI host · press s to save the file") {
			t.Fatal(s)
		}
		key(m, "s")
		if m.file == nil || m.file.viewer != nil || m.file.cancel != nil {
			t.Fatal("save unavailable")
		}
	}
}

func TestCancelFetchBeforeOpening(t *testing.T) {
	tmp, log := fakeDesktop(t, recordArguments)
	folder := &mediaFolder{}
	defer folder.close()
	// the whole file can arrive just before the user leaves.
	for _, failure := range []error{context.Canceled, nil} {
		ctx, cancel := context.WithCancel(t.Context())
		var result mediaResult
		err := result.open(ctx, fetch(func(ctx context.Context, w io.Writer) error {
			if err := serve(samples["audio/wav"].data)(ctx, w); err != nil {
				return err
			}
			if len(leftovers(t, tmp)) != 1 {
				t.Error("no file during the fetch")
			}
			cancel()
			<-ctx.Done()
			return failure
		}), folder, session.Upload{Type: "audio/wav"})
		if err == nil || result.opened != nil || len(leftovers(t, tmp)) != 0 {
			t.Fatal("cancelled fetch opened or kept a file", err)
		}
	}
	if _, err := os.Stat(log); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("opener ran")
	}
}

// the opener stays in the foreground until the test writes to the pipe.
func TestViewerWhileOpenerRuns(t *testing.T) {
	tmp, _ := fakeDesktop(t, `read code < "$OPENER_LOG"; exit $code`)
	pipe := os.Getenv("OPENER_LOG")
	if err := syscall.Mkfifo(pipe, 0600); err != nil {
		t.Fatal(err)
	}
	finish := func(code string) {
		t.Helper()
		if err := os.WriteFile(pipe, []byte(code+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := fileFixture(t)
	defer m.media.close()
	typeKeys(m, "draft")
	key(m, "esc")
	m.active.messages[m.active.selected].Uploads = []session.Upload{{Name: "tone", Type: "audio/wav"}, {Name: "other", Type: "audio/wav"}}
	key(m, "o")
	start := func() func() any {
		t.Helper()
		if key(m, "enter") == nil {
			t.Fatal("viewer is busy")
		}
		result := mediaResult{viewer: m.file.viewer}
		if err := result.open(t.Context(), serve(samples["audio/wav"].data), m.media, session.Upload{Type: "audio/wav"}); err != nil {
			t.Fatal(err)
		}
		_, wait := m.Update(result)
		if wait == nil || m.file.cancel != nil || !strings.Contains(m.render(), "Opened in the default program") {
			t.Fatal(m.render())
		}
		return func() any { return wait() }
	}

	wait := start()
	finish("3")
	m.Update(wait())
	if s := m.render(); !strings.Contains(s, "could not open the file · press s") {
		t.Fatal(s)
	}

	// a failure that comes late belongs to neither a new attempt nor another file.
	wait = start()
	key(m, "enter")
	viewer, cancel := m.file.viewer, m.file.cancel
	finish("3")
	m.Update(wait())
	if m.file.viewer != viewer || m.file.cancel == nil {
		t.Fatal("late failure ended another attempt")
	}
	cancel()
	m.Update(mediaResult{viewer: viewer})
	wait = start()
	key(m, "right")
	viewer = m.file.viewer
	finish("3")
	m.Update(wait())
	if m.file.viewer != viewer || viewer.status != "" {
		t.Fatal("late failure reached another file")
	}

	wait = start()
	key(m, "esc")
	finish("0")
	if msg := wait(); msg != nil || m.file != nil || m.active.draft != "draft" {
		t.Fatal("wrong state after success", msg)
	}
	if len(leftovers(t, tmp)) != 1 {
		t.Fatal("only the copy of the successful opener must stay")
	}
	m.media.close()
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Fatal("files left after exit", entries, err)
	}
	if _, err := m.media.create(".wav", 1); err == nil {
		t.Fatal("late fetch created a file after exit")
	}
}

func TestMediaFolderPaths(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir("-a", 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", "-a")
	folder := &mediaFolder{}
	defer folder.close()
	f, err := folder.create(".wav", 1)
	if err != nil || !filepath.IsAbs(f.Name()) {
		t.Fatal("the path can look like an option", err)
	}
	_ = f.Close()
}

// a cleaner removes the folder, and something else takes its path.
var replacements = map[string]func(t *testing.T, path, other string){
	"nothing": func(*testing.T, string, string) {},
	"folder": func(t *testing.T, path, _ string) {
		if err := errors.Join(os.Mkdir(path, 0700), os.WriteFile(filepath.Join(path, "precious"), nil, 0600)); err != nil {
			t.Fatal(err)
		}
	},
	"symlink": func(t *testing.T, path, other string) {
		if err := errors.Join(os.WriteFile(filepath.Join(other, "precious"), nil, 0600), os.Symlink(other, path)); err != nil {
			t.Fatal(err)
		}
	},
}

func checkUntouched(t *testing.T, kind, path string) {
	t.Helper()
	if kind == "nothing" {
		return
	}
	if entries, err := os.ReadDir(path); err != nil || len(entries) != 1 || entries[0].Name() != "precious" {
		t.Fatal("touched a folder that is not ours", entries, err)
	}
}

func TestReplacedMediaFolder(t *testing.T) {
	for kind, replace := range replacements {
		t.Run(kind, func(t *testing.T) {
			tmp, log := fakeDesktop(t, recordArguments)
			other := t.TempDir()
			folder := &mediaFolder{}
			defer folder.close()
			first, err := folder.create(".wav", 1)
			if err != nil {
				t.Fatal(err)
			}
			_ = first.Close()
			old := filepath.Dir(first.Name())
			swap := func(path string) {
				if err := os.Rename(path, filepath.Join(tmp, "moved-"+filepath.Base(path))); err != nil {
					t.Fatal(err)
				}
				replace(t, path, other)
			}
			swap(old)
			second, err := folder.create(".wav", 1)
			if err != nil || filepath.Dir(second.Name()) == old {
				t.Fatal("kept using the old path", err)
			}
			_ = second.Close()
			checkUntouched(t, kind, old)

			// the same during a fetch. the file is complete but the path is not ours.
			if err := os.RemoveAll(other); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(other, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Dir(second.Name())
			var result mediaResult
			err = result.open(t.Context(), fetch(func(ctx context.Context, w io.Writer) error {
				swap(path)
				return serve(samples["audio/wav"].data)(ctx, w)
			}), folder, session.Upload{Type: "audio/wav"})
			if err == nil || !strings.Contains(err.Error(), "folder was removed") {
				t.Fatal("opened a path that is not ours", err)
			}
			if _, err := os.Stat(log); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("opener ran")
			}
			checkUntouched(t, kind, path)
			folder.close()
			checkUntouched(t, kind, path)
			if files := leftovers(t, tmp); kind == "nothing" && len(files) != 0 {
				t.Fatal("our own files survived in the moved folder", files)
			}
		})
	}
}

func TestLockRefusesReplacedFolder(t *testing.T) {
	for kind, replace := range replacements {
		t.Run(kind, func(t *testing.T) {
			path, other := filepath.Join(t.TempDir(), "folder"), t.TempDir()
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			folder, err := openFolder(path)
			if err != nil {
				t.Fatal(err)
			}
			defer folder.close()
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			replace(t, path, other)
			if folder.claim() == nil {
				t.Fatal("locked a folder that is not at its path")
			}
		})
	}
}

func TestNewFolderLosesRaceWithSweep(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	var paths []string
	folder := &mediaFolder{}
	defer folder.close()
	folder.created = func(path string) {
		paths = append(paths, path)
		if len(paths) == 1 {
			sweepMedia()
		}
	}
	f, err := folder.create(".wav", 1)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if len(paths) != 2 || filepath.Dir(f.Name()) != paths[1] {
		t.Fatal("no second folder", paths)
	}
	if _, err := os.Lstat(paths[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the sweep did not take the first folder")
	}
}

func TestMediaCopyLimit(t *testing.T) {
	fakeDesktop(t, recordArguments)
	folder := &mediaFolder{}
	defer folder.close()
	first, err := folder.create(".wav", maxMediaBytes-10)
	if err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	last, err := folder.create(".wav", 10)
	if err != nil {
		t.Fatal(err)
	}
	_ = last.Close()
	var result mediaResult
	err = result.open(t.Context(), fetch(func(context.Context, io.Writer) error { t.Error("unexpected fetch"); return nil }), folder, session.Upload{Type: "audio/wav", Size: 1})
	if err == nil || !strings.Contains(err.Error(), "1 GiB") || !strings.Contains(err.Error(), "press s") {
		t.Fatal(err)
	}
	last.remove()
	last.remove()
	for _, size := range []int64{11, 10} {
		f, err := folder.create(".wav", size)
		if (err == nil) != (size == 10) {
			t.Fatal("wrong count after a removal", size, err)
		}
		if err == nil {
			_ = f.Close()
		}
	}
}

func TestOpenerThatCannotStart(t *testing.T) {
	tmp, _ := fakeDesktop(t, recordArguments)
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), name), []byte("#!/missing/interpreter\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	folder := &mediaFolder{}
	defer folder.close()
	var result mediaResult
	err := result.open(t.Context(), serve(samples["audio/wav"].data), folder, session.Upload{Type: "audio/wav", Size: 100})
	if err == nil || !strings.Contains(err.Error(), "could not open") || len(leftovers(t, tmp)) != 0 || folder.folder.used != 0 {
		t.Fatal("copy kept or wrong message", err)
	}
}

func TestOpenerIsDetached(t *testing.T) {
	// the script waits, so its session can be read while it runs.
	fakeDesktop(t, `echo noise; echo noise >&2; read input; echo "$$ $input" > "$OPENER_LOG"; read done < "$OPENER_LOG"`)
	pipe := os.Getenv("OPENER_LOG")
	if err := syscall.Mkfifo(pipe, 0600); err != nil {
		t.Fatal(err)
	}
	terminal := filepath.Join(t.TempDir(), "terminal")
	if err := os.WriteFile(terminal, []byte("typed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(terminal)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(terminal, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	folder := &mediaFolder{}
	defer folder.close()
	stdin, stdout, stderr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = in, out, out
	var result mediaResult
	err = result.open(t.Context(), serve(samples["audio/wav"].data), folder, session.Upload{Type: "audio/wav"})
	os.Stdin, os.Stdout, os.Stderr = stdin, stdout, stderr
	if err != nil {
		t.Fatal(err)
	}
	line, err := os.ReadFile(pipe)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	var input string
	_, _ = fmt.Sscan(string(line), &pid, &input)
	session, err := unix.Getsid(pid)
	if werr := os.WriteFile(pipe, []byte("\n"), 0600); werr != nil {
		t.Fatal(werr)
	}
	if exit := <-result.opened; err != nil || exit != nil {
		t.Fatal(err, exit)
	}
	if session != pid {
		t.Error("opener shares the session of the tui")
	}
	if data, err := os.ReadFile(terminal); err != nil || string(data) != "typed\n" || input != "" {
		t.Errorf("opener reached the terminal: %q %q", data, input)
	}
}

// the test starts this one again as a second process.
func TestMediaHolder(t *testing.T) {
	if os.Getenv("MEDIA_HOLDER") == "" {
		t.Skip("helper process")
	}
	f, err := (&mediaFolder{}).create(".wav", 1)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println(f.Name())
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestSweepKeepsRunningInstance(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestMediaHolder$")
	cmd.Env = append(os.Environ(), "MEDIA_HOLDER=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	path := strings.TrimSpace(line)
	if err != nil || filepath.Dir(filepath.Dir(path)) != tmp {
		t.Fatal("helper failed", line, err)
	}
	sweepMedia()
	if _, err := os.Stat(path); err != nil {
		t.Fatal("deleted the file of a running tui")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if cmd.Wait() == nil {
		t.Fatal("helper was not killed")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("a crash should leave the file")
	}
	sweepMedia()
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("leftover of the crashed run survived")
	}
}

func TestSweepRefusesOtherEntries(t *testing.T) {
	tmp, target := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	name := func(letter string) string {
		return filepath.Join(tmp, mediaPrefix+strings.Repeat(letter, 26))
	}
	keep := []string{filepath.Join(target, "precious"), name("B"), name("C"), name("D"), filepath.Join(tmp, mediaPrefix+"work")}
	if err := errors.Join(
		os.WriteFile(keep[0], nil, 0600),
		os.Symlink(target, keep[1]),
		os.WriteFile(keep[2], nil, 0600),
		os.Mkdir(keep[3], 0755), //nolint:gosec // others can enter this one on purpose
		os.Mkdir(keep[4], 0700),
		os.Mkdir(name("A"), 0700),
	); err != nil {
		t.Fatal(err)
	}
	sweepMedia()
	for _, path := range keep {
		if _, err := os.Lstat(path); err != nil {
			t.Error("deleted", path)
		}
	}
	if _, err := os.Lstat(name("A")); !errors.Is(err, os.ErrNotExist) {
		t.Error("leftover survived")
	}
}

func TestLockRefusesOtherOwner(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root owns the system folders")
	}
	// on linux only the owner differs from a folder that the lock accepts.
	for _, path := range []string{"/root", "/var/root"} {
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			if _, err := lockFolder(path); err == nil {
				t.Fatal("locked", path)
			}
			return
		}
	}
	t.Skip("no folder of another user")
}
