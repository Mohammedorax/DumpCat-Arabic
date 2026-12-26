package api

import (
	"bufio"
	"bytes"
	"dumpcat/internal/auth"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// DesktopBridge is connected only to the Windows launcher via inherited pipes.
// One short-lived, single-use ticket per launch. Credentials never enter the URL.
type DesktopBridge struct {
	Host                    string
	PrepareStop             func() bool
	Command                 func(string) string
	mu                      sync.Mutex
	ticket, password, setup string
	expires                 time.Time
}

func (d *DesktopBridge) Run(in io.Reader, out io.Writer, setup string) {
	if setup != "" {
		fmt.Fprintln(out, "READY NEW")
	} else {
		fmt.Fprintln(out, "READY EXISTING")
	}
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		// Windows UTF-8 console streams can prefix the first command with a BOM.
		line := strings.TrimPrefix(sc.Text(), "\uFEFF")
		if (line == "BACKUP" || line == "STATUS") && d.Command != nil {
			fmt.Fprintln(out, d.Command(line))
			continue
		}
		if line == "UPDATE" && d.PrepareStop != nil {
			if d.PrepareStop() {
				fmt.Fprintln(out, "STOPPING")
				return
			}
			fmt.Fprintln(out, "BUSY")
			continue
		}
		if line == "STOP" {
			return
		}
		if !strings.HasPrefix(line, "OPEN ") {
			continue
		}
		password := strings.TrimPrefix(line, "OPEN ")
		if len(password) != 44 {
			fmt.Fprintln(out, "OPEN")
			continue
		}
		token := auth.RandomToken(32)
		d.mu.Lock()
		d.ticket, d.password, d.setup, d.expires = token, password, setup, time.Now().Add(time.Minute)
		d.mu.Unlock()
		fmt.Fprintln(out, "OPEN "+token)
	}
}

func (d *DesktopBridge) redeem(ticket string) (string, string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ticket == "" || !auth.ConstantTimeEqual(d.ticket, ticket) || !time.Now().Before(d.expires) {
		return "", "", false
	}
	p, t := d.password, d.setup
	d.ticket, d.password, d.setup = "", "", ""
	return p, t, true
}

func (s *Server) desktopLogin(w http.ResponseWriter, r *http.Request) error {
	if s.Desktop == nil || s.Desktop.Host == "" || r.Host != s.Desktop.Host || r.Header.Get("Origin") != "http://"+s.Desktop.Host || !strings.HasPrefix(r.RemoteAddr, "127.0.0.1:") {
		return errf(403, "local desktop only")
	}
	var input struct{ Ticket string }
	if err := readJSON(r, &input); err != nil {
		return err
	}
	pass, tok, ok := s.Desktop.redeem(input.Ticket)
	if !ok {
		return errf(401, "desktop ticket expired")
	}
	n, err := s.Store.CountUsers()
	if err != nil {
		return err
	}
	data, _ := json.Marshal(map[string]string{"username": "admin", "password": pass, "setup_token": tok})
	r.Body = io.NopCloser(bytes.NewReader(data))
	if n == 0 && tok != "" {
		return s.authSetup(w, r)
	}
	return s.authLogin(w, r)
}
