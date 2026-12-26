// Package peer owns a dedicated Syncthing instance. The management API is
// loopback-only, authenticated and never shared with the desktop web view.
package peer

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Engine struct {
	ctx                   context.Context
	cancel                context.CancelFunc
	done                  chan struct{}
	mu                    sync.Mutex
	client                *http.Client
	base, key, id, remote string
}

func (e *Engine) ID() string { return e.id }
func (e *Engine) Close()     { e.cancel(); <-e.done }

func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	name := "syncthing"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(filepath.Dir(exe), name), nil
}

func Start(ctx context.Context, root string) (*Engine, error) {
	exe, err := executable()
	if err != nil {
		return nil, err
	}
	return start(ctx, root, exe, "", "")
}

func randomKey() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func command(exe, root string, args ...string) *exec.Cmd {
	args = append(args, "--home="+root)
	cmd := exec.Command(exe, args...)
	cmd.Dir = root
	for _, item := range os.Environ() {
		k, _, _ := strings.Cut(item, "=")
		k = strings.ToUpper(k)
		if !strings.HasPrefix(k, "ST") && !strings.HasPrefix(k, "DUMPCAT_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	hide(cmd)
	return cmd
}

func ensureConfig(ctx context.Context, exe, root, listen string) error {
	path := filepath.Join(root, "config.xml")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		cmd := command(exe, root, "generate", "--gui-user=dumpcat", "--gui-password=-")
		cmd.Stdin = strings.NewReader(randomKey() + "\n")
		if err = cmd.Start(); err != nil {
			return err
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err = <-done:
			if err != nil {
				return fmt.Errorf("Syncthing generate: %w", err)
			}
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-done
			return ctx.Err()
		}
		if listen != "" {
			if err = labConfig(path, listen); err != nil {
				return err
			}
		}
	} else if err != nil {
		return err
	}
	// Never start a GUI without authentication or adopt an unrelated profile.
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg struct {
		User      string   `xml:"gui>user"`
		Password  string   `xml:"gui>password"`
		Addresses []string `xml:"options>listenAddress"`
		Global    bool     `xml:"options>globalAnnounceEnabled"`
		Local     bool     `xml:"options>localAnnounceEnabled"`
		Relay     bool     `xml:"options>relaysEnabled"`
		NAT       bool     `xml:"options>natEnabled"`
	}
	if err = xml.Unmarshal(b, &cfg); err != nil {
		return err
	}
	if cfg.User != "dumpcat" || cfg.Password == "" {
		return errors.New("invalid private Syncthing profile")
	}
	if listen != "" && (len(cfg.Addresses) != 1 || cfg.Addresses[0] != listen || cfg.Global || cfg.Local || cfg.Relay || cfg.NAT) {
		return errors.New("lab profile is not isolated")
	}
	return nil
}

func start(parent context.Context, root, exe, listen, remote string) (*Engine, error) {
	if !filepath.IsAbs(root) || !filepath.IsAbs(exe) {
		return nil, errors.New("absolute paths required")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(exe); err != nil {
		return nil, fmt.Errorf("Syncthing: %w", err)
	}
	initCtx, stop := context.WithTimeout(parent, 30*time.Second)
	defer stop()
	if err := ensureConfig(initCtx, exe, root, listen); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().String()
	ln.Close()
	ctx, cancel := context.WithCancel(parent)
	e := &Engine{ctx: ctx, cancel: cancel, done: make(chan struct{}), key: randomKey(), base: "http://" + addr + "/rest/", remote: remote,
		client: &http.Client{Transport: &http.Transport{}, Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	ready := make(chan error, 1)
	go e.supervise(exe, root, addr, ready)
	select {
	case err = <-ready:
	case <-initCtx.Done():
		err = fmt.Errorf("Syncthing initialization: %w", initCtx.Err())
	}
	if err != nil {
		e.Close()
		return nil, err
	}
	return e, nil
}

func (e *Engine) supervise(exe, root, addr string, ready chan error) {
	defer close(e.done)
	defer e.client.CloseIdleConnections()
	defer e.cancel()
	for n := 0; e.ctx.Err() == nil; {
		cmd := command(exe, root, "serve", "--no-restart", "--no-browser", "--no-upgrade", "--gui-address="+addr)
		// Direct child (no secondary monitor); the desktop owns this lifetime.
		cmd.Env = append(cmd.Env, "STGUIAPIKEY="+e.key, "STMONITORED=yes")
		err := cmd.Start()
		if err != nil {
			if ready != nil {
				ready <- err
			}
			return
		}
		release, err := guard(cmd)
		if err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			if ready != nil {
				ready <- err
			}
			return
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		if ready != nil {
			for {
				var result struct {
					ID string `json:"myID"`
				}
				if err = e.call("GET", "system/status", nil, &result); err == nil && validID(result.ID) {
					e.id = result.ID
					ready <- nil
					ready = nil
					break
				}
				select {
				case err = <-done:
					release()
					ready <- fmt.Errorf("Syncthing early exit (%v)", err)
					return
				case <-e.ctx.Done():
					_ = cmd.Process.Kill()
					<-done
					release()
					return
				case <-time.After(180 * time.Millisecond):
				}
			}
		}
		started := time.Now()
		select {
		case <-e.ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = e.request(shutdown, "POST", "system/shutdown", nil, nil)
			cancel()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
			release()
			return
		case <-done:
			release()
			if time.Since(started) > time.Minute {
				n = 0
			}
			if n >= 4 {
				return
			}
			select {
			case <-time.After(time.Second << n):
			case <-e.ctx.Done():
				return
			}
			n++
		}
	}
}

func (e *Engine) call(method, path string, payload, out any) error {
	return e.request(e.ctx, method, path, payload, out)
}
func (e *Engine) request(ctx context.Context, method, path string, payload, out any) error {
	var data []byte
	var err error
	if payload != nil {
		data, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, e.base+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", e.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Syncthing %s %s: %s", method, path, resp.Status)
	}
	if out == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}
