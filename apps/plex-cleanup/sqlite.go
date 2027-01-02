package main

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>
static int bind_text_copy(sqlite3_stmt *s, int i, const char *v) { return sqlite3_bind_text(s,i,v,-1,SQLITE_TRANSIENT); }
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

type database struct {
	db   *C.sqlite3
	lock *os.File
}

func openDB(path string) (*database, error) {
	lock, e := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		lock.Close()
		return nil, fmt.Errorf("database already in use")
	}
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	var db *C.sqlite3
	if C.sqlite3_open(p, &db) != C.SQLITE_OK {
		if db != nil {
			C.sqlite3_close(db)
		}
		lock.Close()
		return nil, fmt.Errorf("open database")
	}
	d := &database{db: db, lock: lock}
	if e := os.Chmod(path, 0600); e != nil {
		d.close()
		return nil, e
	}
	for _, q := range []string{"PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL", "PRAGMA busy_timeout=5000", "CREATE TABLE IF NOT EXISTS app_state (id INTEGER PRIMARY KEY CHECK(id=1), data TEXT NOT NULL)"} {
		if err := d.exec(q); err != nil {
			d.close()
			return nil, err
		}
	}
	return d, nil
}
func (d *database) exec(q string) error {
	p := C.CString(q)
	defer C.free(unsafe.Pointer(p))
	if C.sqlite3_exec(d.db, p, nil, nil, nil) != C.SQLITE_OK {
		return fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.db)))
	}
	return nil
}
func (d *database) close() {
	C.sqlite3_close(d.db)
	if d.lock != nil {
		d.lock.Close()
	}
}
func (d *database) load(v any) (bool, error) {
	q := C.CString("SELECT data FROM app_state WHERE id=1")
	defer C.free(unsafe.Pointer(q))
	var st *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(d.db, q, -1, &st, nil) != C.SQLITE_OK {
		return false, fmt.Errorf("prepare state")
	}
	defer C.sqlite3_finalize(st)
	switch C.sqlite3_step(st) {
	case C.SQLITE_ROW:
		return true, json.Unmarshal([]byte(C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(st, 0))))), v)
	case C.SQLITE_DONE:
		return false, nil
	default:
		return false, fmt.Errorf("read state")
	}
}
func (d *database) save(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	q := C.CString("INSERT INTO app_state(id,data) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data")
	defer C.free(unsafe.Pointer(q))
	var st *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(d.db, q, -1, &st, nil) != C.SQLITE_OK {
		return fmt.Errorf("prepare state")
	}
	defer C.sqlite3_finalize(st)
	s := C.CString(string(b))
	defer C.free(unsafe.Pointer(s))
	if C.bind_text_copy(st, 1, s) != C.SQLITE_OK || C.sqlite3_step(st) != C.SQLITE_DONE {
		return fmt.Errorf("save state")
	}
	return nil
}
