package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"syscall"
	"time"
)

var errRemovalState = errors.New("removal queue unavailable")
var errRemovalConflict = errors.New("removal queue conflict")

const maxRemovalJobs = 10000

// Only plan metadata is stored. No credentials, media paths, or manager payloads
// are written.
type removalDisk struct {
	Emails  map[string]string      `json:"emails,omitempty"`
	Version int                    `json:"version"`
	Jobs    map[string]*removalJob `json:"jobs"`
}
type removalJob struct {
	Watch   []string `json:"watch,omitempty"`
	Alerts  []notice `json:"alerts,omitempty"`
	SavedID string   `json:"savedId,omitempty"`
	Job
	CreatedAt  time.Time `json:"createdAt"`
	Sections   []string  `json:"sections"`
	Scope      string    `json:"scope"`
	ReviewerID string    `json:"reviewerId,omitempty"`
	ReviewedAt time.Time `json:"reviewedAt,omitempty"`
	Failure    string    `json:"failure,omitempty"`
}
type removalStore struct{ dir, name string }

func openRemovalStore(dir, server string) (*removalStore, error) {
	if !filepath.IsAbs(dir) || !keepServerID(server) {
		return nil, errRemovalState
	}
	st, e := os.Lstat(dir)
	if e != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
		return nil, errRemovalState
	}
	s := &removalStore{dir: dir, name: "removals-" + server + ".json"}
	if e = s.update(time.Now(), func(*removalDisk) error { return nil }); e != nil {
		return nil, e
	}
	return s, nil
}
func removalPrivateFile(path string, flags int) (*os.File, error) {
	fd, e := syscall.Open(path, flags|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), path)
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		f.Close()
		return nil, errRemovalState
	}
	return f, nil
}
func (s *removalStore) read() (*removalDisk, error) {
	d := &removalDisk{Version: 1, Jobs: map[string]*removalJob{}}
	f, e := removalPrivateFile(filepath.Join(s.dir, s.name), syscall.O_RDONLY)
	if os.IsNotExist(e) {
		return d, nil
	}
	if e != nil {
		return nil, errRemovalState
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || st.Size() > 64<<20 {
		return nil, errRemovalState
	}
	dec := json.NewDecoder(io.LimitReader(f, (64<<20)+1))
	dec.DisallowUnknownFields()
	if dec.Decode(d) != nil || dec.Decode(new(any)) != io.EOF || !validRemovalDisk(d) {
		return nil, errRemovalState
	}
	return d, nil
}

// Never commit a transition that would prevent the next queue read.
func validRemovalDisk(d *removalDisk) bool {
	if d.Version != 1 || d.Jobs == nil || len(d.Jobs) > maxRemovalJobs {
		return false
	}
	for id, j := range d.Jobs {
		if j == nil || id != j.ID || !removalID(id) || !keepNumeric(j.UserID) || j.Files <= 0 || j.Bytes < 0 || len(j.Targets) == 0 || len(j.Sections) == 0 || j.Scope == "" ||
			(j.Status != "awaiting_review" && j.Status != "pending" && j.Status != "cancelled" && j.Status != "complete" && j.Status != "partial" && j.Status != "uncertain" && j.Status != "blocked" && j.Status != "executing" && j.Status != "rejected") ||
			(j.Status == "pending" && j.Deadline.IsZero()) {
			return false
		}
	}
	return true
}
func (s *removalStore) write(d *removalDisk) error {
	f, e := os.CreateTemp(s.dir, ".removals-*")
	if e != nil {
		return errRemovalState
	}
	name := f.Name()
	defer os.Remove(name)
	e = f.Chmod(0600)
	if e == nil {
		e = json.NewEncoder(f).Encode(d)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil || ce != nil {
		return errRemovalState
	}
	st, e := os.Stat(name)
	if e != nil || st.Size() > 64<<20 {
		return errRemovalState
	}
	if os.Rename(name, filepath.Join(s.dir, s.name)) != nil {
		return errRemovalState
	}
	dir, e := os.Open(s.dir)
	if e != nil {
		return errRemovalState
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return errRemovalState
	}
	return nil
}

// Lock and reload on every transaction, including across server processes.
// Atomic rename and directory sync make a committed plan survive a restart.
func (s *removalStore) update(now time.Time, fn func(*removalDisk) error) error {
	if s == nil {
		return errRemovalState
	}
	lock, e := removalPrivateFile(filepath.Join(s.dir, s.name+".lock"), syscall.O_CREAT|syscall.O_RDWR)
	if e != nil {
		return errRemovalState
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX) != nil {
		return errRemovalState
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	d, e := s.read()
	if e != nil {
		return e
	}
	original, e := json.Marshal(d)
	if e != nil {
		return errRemovalState
	}
	if e = fn(d); e != nil {
		return e
	}
	if !validRemovalDisk(d) {
		return errRemovalState
	}
	after, e := json.Marshal(d)
	if e != nil {
		return errRemovalState
	}
	if reflect.DeepEqual(original, after) {
		return nil
	}
	return s.write(d)
}
func removalHistory(d *removalDisk, actor string) []*removalJob {
	out := []*removalJob{}
	for _, j := range d.Jobs {
		if j.UserID == actor {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}
