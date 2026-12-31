// Package atomicfile replaces files whole: a reader, or the next run after a
// crash, finds the old content or the new, never part of either.
package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Write replaces path with data, making its directory if need be. It writes
// a temp file of its own beside path, so writers of the same file never
// share one (#941), and renames it over path. The data reaches the disk
// before the rename: otherwise a power cut can keep the rename and lose the
// data, leaving path full of NUL bytes (#1138).
func Write(path string, data []byte, perm os.FileMode) error {
	return write(path, data, perm, true)
}

// WriteNoSync is Write without waiting for the disk, for a file rewritten so
// often that the wait is felt. A power cut may cost its content.
func WriteNoSync(path string, data []byte, perm os.FileMode) error {
	return write(path, data, perm, false)
}

func write(path string, data []byte, perm os.FileMode, sync bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil && sync {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, perm)
	}
	if err == nil {
		err = Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// renameAttempts and renameBackoff bound Rename's retries: waits of 25, 50,
// 75, 100 and 125 ms, under 400 ms in all.
const renameAttempts = 6

var renameBackoff = 25 * time.Millisecond

// rename is os.Rename; tests swap it.
var rename = os.Rename

var activeRenames sync.Map // destination path -> completion channel of the last queued rename

func renameOnce(src, dst string) error {
	// Concurrent replacements of the same file on Windows can deny each
	// other access on every retry. Queue just the syscall, not the backoff.
	if runtime.GOOS == "windows" {
		done := make(chan struct{})
		if prev, busy := activeRenames.Swap(dst, done); busy {
			<-prev.(chan struct{})
		}
		defer func() {
			activeRenames.CompareAndDelete(dst, done)
			close(done)
		}()
	}
	return rename(src, dst)
}

// Rename is os.Rename retried for a moment. On Windows a rename over a file
// another process holds open (Defender's scan, the search indexer, a reader
// without FILE_SHARE_DELETE) fails with "Access is denied" or a sharing
// violation until it lets go (#941). Only a missing src fails at once.
func Rename(src, dst string) error {
	var err error
	for attempt := range renameAttempts {
		if err = renameOnce(src, dst); err == nil || errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if attempt < renameAttempts-1 {
			time.Sleep(renameBackoff * time.Duration(attempt+1))
		}
	}
	return err
}

// Writer writes one file in the background, so a caller on the UI thread
// never waits on the disk, a scan or Rename's retries. Writes never overlap
// and only the latest data waiting is written.
type Writer struct {
	path  string
	perm  os.FileMode
	onErr func(error) // called on the writing goroutine

	mu      sync.Mutex
	pending []byte
	busy    bool
	idle    *sync.Cond
}

// NewWriter writes path with perm; onErr, if not nil, hears of each failed
// write.
func NewWriter(path string, perm os.FileMode, onErr func(error)) *Writer {
	w := &Writer{path: path, perm: perm, onErr: onErr}
	w.idle = sync.NewCond(&w.mu)
	return w
}

// Save queues data to replace the file, in place of any data still queued.
// The caller must not change data after.
func (w *Writer) Save(data []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = data
	if !w.busy {
		w.busy = true
		go w.run()
	}
}

func (w *Writer) run() {
	w.mu.Lock()
	for w.pending != nil {
		data := w.pending
		w.pending = nil
		w.mu.Unlock()
		if err := Write(w.path, data, w.perm); err != nil && w.onErr != nil {
			w.onErr(err)
		}
		w.mu.Lock()
	}
	w.busy = false
	w.idle.Broadcast()
	w.mu.Unlock()
}

// Flush waits until what was saved is written, as before the app quits.
func (w *Writer) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for w.busy {
		w.idle.Wait()
	}
}
