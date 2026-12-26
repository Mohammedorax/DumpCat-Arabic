package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"dumpcat/internal/config"
	"filippo.io/age"
)

// Configuration packages deliberately omit runtime tokens, logs, and backup payloads.
type portableConfig struct {
	Format        string
	Key, Database []byte
	Login         string
}

func transferConfig(mode, dir, file string) error {
	in := bufio.NewReader(os.Stdin)
	line, e := in.ReadString('\n')
	if e != nil {
		return e
	}
	pass := strings.TrimPrefix(strings.TrimSpace(line), "\ufeff")
	if len(pass) < 12 {
		return errors.New("passphrase too short")
	}
	dbPath := filepath.Join(dir, "dumpcat.db")
	keyPath := filepath.Join(dir, "master.key")
	if mode == "export" {
		key, err := os.ReadFile(keyPath)
		if err != nil {
			return err
		}
		db, err := sql.Open("sqlite", dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		tmp, err := os.MkdirTemp(dir, ".export-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		snap := filepath.Join(tmp, "snapshot.db")
		if _, err = db.Exec("VACUUM INTO ?", snap); err != nil {
			return err
		}
		data, err := os.ReadFile(snap)
		if err != nil {
			return err
		}
		if len(data) > 256<<20 {
			return errors.New("configuration exceeds 256 MiB")
		}
		login, _ := in.ReadString('\n')
		recipient, err := age.NewScryptRecipient(pass)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		complete := false
		defer func() {
			f.Close()
			if !complete {
				os.Remove(file)
			}
		}()
		w, err := age.Encrypt(f, recipient)
		if err != nil {
			return err
		}
		if err = json.NewEncoder(w).Encode(portableConfig{"DumpCat2", key, data, strings.TrimSpace(login)}); err != nil {
			return err
		}
		if err = w.Close(); err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		complete = true
		return nil
	}
	if mode != "import" {
		return errors.New("invalid operation")
	}
	identity, e := age.NewScryptIdentity(pass)
	if e != nil {
		return e
	}
	identity.SetMaxWorkFactor(19)
	f, e := os.Open(file)
	if e != nil {
		return e
	}
	defer f.Close()
	reader, e := age.Decrypt(f, identity)
	if e != nil {
		return e
	}
	raw, e := io.ReadAll(io.LimitReader(reader, 350<<20))
	if e != nil {
		return e
	}
	var data portableConfig
	if len(raw) >= 350<<20 || json.Unmarshal(raw, &data) != nil || data.Format != "DumpCat2" || len(data.Key) == 0 || len(data.Database) == 0 {
		return errors.New("invalid configuration")
	}
	if e = os.Mkdir(dir, 0700); e != nil {
		return e
	}
	if e = os.WriteFile(keyPath, data.Key, 0600); e != nil {
		return e
	}
	if e = os.WriteFile(dbPath, data.Database, 0600); e != nil {
		return e
	}
	db, e := sql.Open("sqlite", dbPath)
	if e != nil {
		return e
	}
	defer db.Close()
	var result string
	if db.QueryRow("PRAGMA quick_check").Scan(&result) != nil || result != "ok" {
		return errors.New("invalid database")
	}
	if _, e = db.Exec("DELETE FROM sessions"); e != nil {
		return e
	}
	db.Close()
	st, e := openStoreErr(&config.Config{DataDir: dir})
	if e != nil {
		return e
	}
	defer st.Close()
	fmt.Println(data.Login)
	return nil
}
