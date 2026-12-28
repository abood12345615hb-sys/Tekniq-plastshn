package web

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"psshop/internal/shop"
	"psshop/internal/store"
)

const keepBackups = 14

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".tekniq-*")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

func (a *App) dbPath() string    { return filepath.Join(a.o.DataDir, "shop.db") }
func (a *App) backupDir() string { return filepath.Join(a.o.DataDir, "backups") }

// Backup writes today's copy, and a second one to the folder the manager chose.
func (a *App) Backup() error {
	if err := os.MkdirAll(a.backupDir(), 0o700); err != nil {
		return err
	}
	name := "tekniq-pro-" + time.UnixMilli(a.o.Now()).Format("2006-01-02") + ".db"
	target, tmp := filepath.Join(a.backupDir(), name), filepath.Join(a.backupDir(), "new.tmp")
	os.Remove(tmp)
	var err error
	var extra string
	a.o.Shop.Read(func(db *store.Store) { err = db.CopyTo(tmp); extra = db.Setting("backup_dir") })
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	old := a.backups()
	for _, n := range old[min(len(old), keepBackups):] {
		os.Remove(filepath.Join(a.backupDir(), n))
	}
	if extra != "" {
		if err := copyFile(target, filepath.Join(extra, name)); err != nil {
			return shop.UserError("حُفظت النسخة هنا، وتعذر نسخها إلى " + extra)
		}
	}
	return nil
}

// AutoBackup makes one copy per day.
func (a *App) AutoBackup() {
	if l := a.backups(); len(l) > 0 && strings.Contains(l[0], time.UnixMilli(a.o.Now()).Format("2006-01-02")) {
		return
	}
	if err := a.Backup(); err != nil {
		log.Println("backup:", err)
	}
}

func (a *App) backups() []string {
	files, _ := filepath.Glob(filepath.Join(a.backupDir(), "tekniq-pro-*.db"))
	for i := range files {
		files[i] = filepath.Base(files[i])
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	return files
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Sync(), dst.Close())
}

func (a *App) backupInfo(r *request) (any, error) {
	return map[string]any{"files": a.backups()}, nil
}

func (a *App) backupNow(r *request) (any, error) {
	if err := a.Backup(); err != nil {
		var ue shop.UserError
		if errors.As(err, &ue) {
			return nil, err
		}
		log.Println("backup:", err)
		return nil, shop.UserError("تعذر حفظ النسخة. تأكد من وجود مساحة كافية")
	}
	return nil, nil
}

func (a *App) backupDownload(w http.ResponseWriter, r *http.Request) {
	if _, err := a.allow(r, managers); err != nil {
		fail(w, err)
		return
	}
	tmp := filepath.Join(a.o.DataDir, fmt.Sprintf("download-%d.tmp", time.Now().UnixNano()))
	defer os.Remove(tmp)
	var err error
	a.o.Shop.Read(func(db *store.Store) { err = db.CopyTo(tmp) })
	if err != nil {
		log.Println("backup:", err)
		fail(w, httpError{500, "تعذر تجهيز النسخة"})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="tekniq-pro-`+time.UnixMilli(a.o.Now()).Format("2006-01-02")+`.db"`)
	http.ServeFile(w, r, tmp)
}

func (a *App) backupRestore(w http.ResponseWriter, r *http.Request) {
	u, err := a.allow(r, managers)
	if err != nil {
		fail(w, err)
		return
	}
	tmp := filepath.Join(a.o.DataDir, "restore.tmp")
	defer os.Remove(tmp)
	f, err := os.Create(tmp)
	if err == nil {
		_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, 512<<20))
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		fail(w, shop.UserError("تعذر استلام الملف"))
		return
	}
	if err := store.Check(tmp); err != nil {
		fail(w, shop.UserError("هذا الملف ليس نسخة احتياطية سليمة من النظام"))
		return
	}
	path := a.dbPath()
	safe := filepath.Join(a.o.DataDir, "before-restore.db")
	err = a.o.Shop.Swap(func(old *store.Store) (*store.Store, error) {
		os.Remove(safe)
		if err := old.CopyTo(safe); err != nil {
			return nil, err
		}
		old.Close()
		drop := func() { os.Remove(path + "-wal"); os.Remove(path + "-shm") }
		drop()
		err := os.Rename(tmp, path)
		db, openErr := store.Open(path)
		if err = errors.Join(err, openErr); err == nil {
			DropForeignKeys(db, a.o.Box)
			return db, nil
		}
		if db != nil {
			db.Close()
		}
		drop()
		if back := copyFile(safe, path); back != nil {
			return nil, errors.Join(err, back)
		}
		db, back := store.Open(path)
		return db, errors.Join(err, back)
	})
	if err != nil {
		log.Println("restore:", err)
		fail(w, httpError{500, "تعذرت الاستعادة، وبقيت البيانات الحالية كما هي"})
		return
	}
	log.Printf("restored a backup, requested by %s", u.Name)
	reply(w, 200, nil)
}

// DropForeignKeys forgets console keys sealed on another machine, so those consoles
// show as "not paired" instead of failing later.
func DropForeignKeys(db *store.Store, box shop.Sealer) {
	for _, t := range [][2]string{{"consoles", "credentials"}, {"psn_accounts", "secret"}} {
		var bad []int64
		db.Each(`SELECT id, `+t[1]+` FROM `+t[0]+` WHERE `+t[1]+` IS NOT NULL`, nil, func(scan func(...any)) {
			var id int64
			var b []byte
			scan(&id, &b)
			if _, err := box.Open(b); err != nil {
				bad = append(bad, id)
			}
		})
		for _, id := range bad {
			if t[0] == "consoles" {
				db.MustExec(`UPDATE consoles SET credentials=NULL WHERE id=?`, id)
			} else {
				db.MustExec(`DELETE FROM psn_accounts WHERE id=?`, id)
			}
		}
	}
}
