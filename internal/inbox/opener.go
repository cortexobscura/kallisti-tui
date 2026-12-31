package inbox

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

const mediaPrefix = "kallisti-media-"

var mediaFolderName = regexp.MustCompile(`^` + mediaPrefix + `[A-Z2-7]{26}$`)

// all copies of one run together. nothing deletes them before the run ends.
const maxMediaBytes = 1 << 30

// mediaFolder holds the files this run gave to other programs. an opener returns
// before the program has read the file, so the files stay until the run ends.
// the run keeps the folder locked. the system drops the lock after a crash, and
// that is how the next start knows a leftover from the folder of a running tui.
type mediaFolder struct {
	mu      sync.Mutex
	folder  *lockedFolder
	closed  bool
	created func(path string) // tests only: runs before a new folder is locked.
}

// lockedFolder reads, writes and deletes through its own handles. the path can
// lead to a folder of somebody else after a cleaner removed this one.
type lockedFolder struct {
	path string
	root *os.Root
	lock *os.File
	used int64
}

func openFolder(path string) (*lockedFolder, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	lock, err := root.Open(".")
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	return &lockedFolder{path: path, root: root, lock: lock}, nil
}

func (d *lockedFolder) close() {
	_ = d.lock.Close()
	_ = d.root.Close()
}

// inPlace tells whether the path still leads to this folder and not to another
// one or a symlink.
func (d *lockedFolder) inPlace() bool {
	held, err := d.lock.Stat()
	if err != nil {
		return false
	}
	current, err := os.Lstat(d.path)
	return err == nil && os.SameFile(held, current)
}

func (d *lockedFolder) delete() {
	entries, _ := fs.ReadDir(d.root.FS(), ".")
	for _, entry := range entries {
		_ = d.root.RemoveAll(entry.Name())
	}
	if d.inPlace() {
		_ = os.Remove(d.path)
	}
	d.close()
}

// mediaCopy is one file for one opener. its size counts until it is removed.
type mediaCopy struct {
	*os.File
	owner  *mediaFolder
	folder *lockedFolder
	name   string
	size   int64
}

func (c *mediaCopy) remove() {
	c.owner.mu.Lock()
	defer c.owner.mu.Unlock()
	if c.folder.root.Remove(c.name) == nil {
		c.folder.used -= c.size
	}
}

func (f *mediaFolder) create(extension string, size int64) (*mediaCopy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	failed := errors.New("cannot create private temporary file · press s to save the file")
	// an absolute path never looks like an option of the opener.
	base, err := filepath.Abs(os.TempDir())
	if err != nil || f.closed {
		return nil, failed
	}
	// the system can clean old temporary folders during a long run.
	if f.folder != nil && !f.folder.inPlace() {
		f.folder.delete()
		f.folder = nil
	}
	for range 3 {
		if f.folder != nil {
			break
		}
		path := filepath.Join(base, mediaPrefix+rand.Text())
		if os.Mkdir(path, 0700) != nil {
			return nil, failed
		}
		if f.created != nil {
			f.created(path)
		}
		// another start can take the new folder for a leftover until it is locked.
		if folder, err := lockFolder(path); err == nil {
			f.folder = folder
		}
	}
	if f.folder == nil {
		return nil, failed
	}
	size = max(0, size)
	if f.folder.used+size > maxMediaBytes {
		return nil, errors.New("over 1 GiB of opened files · press s to save the file")
	}
	name := rand.Text() + extension
	file, err := f.folder.root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, failed
	}
	f.folder.used += size
	return &mediaCopy{file, f, f.folder, name, size}, nil
}

// a fetch that ends after close cannot create a file again.
func (f *mediaFolder) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.folder != nil {
		f.folder.delete()
		f.folder = nil
	}
}

func lockFolder(path string) (*lockedFolder, error) {
	folder, err := openFolder(path)
	if err != nil {
		return nil, err
	}
	if err := folder.claim(); err != nil {
		folder.close()
		return nil, err
	}
	return folder, nil
}

// sweepMedia deletes what crashed runs of this user left behind.
func sweepMedia() {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !mediaFolderName.MatchString(entry.Name()) {
			continue
		}
		if folder, err := lockFolder(filepath.Join(os.TempDir(), entry.Name())); err == nil {
			folder.delete()
		}
	}
}

// openMedia gives the opener a local path that this client chose, never a url,
// a token or a name from the server.
func openMedia(ctx context.Context, c attachments, folder *mediaFolder, u session.Upload, program string) (<-chan error, error) {
	f, err := folder.create(mediaFormats[u.Type].extension, u.Size)
	if err != nil {
		return nil, err
	}
	opened, err := func() (<-chan error, error) {
		defer func() { _ = f.Close() }()
		if err := c.ReadAttachment(ctx, u, f); err != nil {
			return nil, err
		}
		if !matchesType(u.Type, f) {
			return nil, errors.New("content does not match the file type · press s to save the file")
		}
		if f.Close() != nil {
			return nil, errors.New("cannot finish temporary file")
		}
		if ctx.Err() != nil {
			return nil, errors.New("opening cancelled")
		}
		// the opener gets a path, so it must still lead to the checked file.
		if !f.folder.inPlace() {
			return nil, errors.New("the temporary folder was removed · Enter tries again · s saves")
		}
		return startOpener(program, f)
	}()
	if err != nil {
		f.remove()
	}
	return opened, err
}

const openerFailed = "the default program could not open the file · press s to save it"

// xdg-open can run until the user closes the program, so nothing waits for it
// here. it gets no context either: leaving the viewer or the tui must not close
// a window of the user.
func startOpener(program string, f *mediaCopy) (<-chan error, error) {
	// #nosec G204 -- a fixed program name found on PATH and a path from mediaFolder.
	cmd := exec.Command(program, f.Name())
	// the null device on all three streams and no controlling terminal, so that
	// it cannot write into the interface.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	cmd.SysProcAttr = detached()
	if cmd.Start() != nil {
		return nil, errors.New(openerFailed)
	}
	exit := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		if err != nil {
			f.remove()
		}
		exit <- err
	}()
	return exit, nil
}

// openerExit reports a failure to the viewer that opened the file.
func openerExit(ctx context.Context, viewer *mediaViewer, exit <-chan error) tea.Cmd {
	return func() tea.Msg {
		select {
		case err := <-exit:
			if err != nil {
				return mediaResult{viewer: viewer, status: openerFailed}
			}
		case <-ctx.Done():
		}
		return nil
	}
}
