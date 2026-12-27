//go:build linux

// Disposable two-VM integration test. Guests use separate private subnets without external routes or shared disks.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"dumpcat/internal/folderpack"
	"dumpcat/internal/peer"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const n = 1000000000
const batches = 64

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func bytesIn() int64 {
	b, e := os.ReadFile("/sys/class/net/eth0/statistics/rx_bytes")
	must(e)
	v, e := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	must(e)
	return v
}
func check(p string) string {
	f, e := os.Open(p)
	must(e)
	defer f.Close()
	h := sha256.New()
	s, e := io.Copy(h, f)
	must(e)
	if s != n {
		panic("size")
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
func main() {
	sender := os.Args[1] == "1"
	me, other := "10.10.0.1", "10.10.1.2"
	if !sender {
		me, other = other, me
	}
	ctx := context.Background()
	start := func() *peer.Engine { x, e := peer.StartLab(ctx, "/data/config", me, other); must(e); return x }
	engine := start()
	defer func() { engine.Close() }()
	var c net.Conn
	if sender {
		l, e := net.Listen("tcp", me+":22888")
		must(e)
		c, e = l.Accept()
		must(e)
		l.Close()
	} else {
		for i := 0; i < 90; i++ {
			v, e := net.DialTimeout("tcp", other+":22888", time.Second)
			if e == nil {
				c = v
				break
			}
			time.Sleep(time.Second)
		}
	}
	if c == nil {
		panic("control channel unavailable")
	}
	defer c.Close()
	reader := bufio.NewReader(c)
	fmt.Fprintln(c, engine.ID())
	var remote string
	_, err := fmt.Fscanln(reader, &remote)
	must(err)
	must(engine.Pair(remote, "Lab", "/data/out", "/data/in"))
	fmt.Fprintln(c, "ready")
	var status string
	_, err = fmt.Fscanln(reader, &status)
	must(err)
	startBytes := bytesIn()
	for i := 1; i <= batches; i++ {
		if sender {
			must(os.MkdirAll("/data/src", 0700))
			f, e := os.Create("/data/src/sample.mp4")
			must(e)
			h := sha256.New()
			_, e = io.CopyN(io.MultiWriter(f, h), rand.Reader, n)
			must(e)
			must(f.Close())
			path, e := folderpack.Backup(ctx, folderpack.Options{Sources: []string{"/data/src"}, Dest: "/data/build", Format: "zip", Level: 1})
			must(e)
			must(os.Remove("/data/src/sample.mp4"))
			name := filepath.Base(path)
			out := "/data/out/" + name
			fmt.Fprintf(c, "%s %x\n", name, h.Sum(nil))
			must(os.Rename(path, out))
			must(engine.Scan(remote))
			var ack int
			_, e = fmt.Fscanln(reader, &ack)
			must(e)
			if ack != i {
				panic("missing receipt")
			}
			must(os.Remove(out))
			must(engine.Scan(remote))
		} else {
			var name, expected string
			_, e := fmt.Fscanln(reader, &name, &expected)
			must(e)
			file := "/data/in/" + filepath.Base(name)
			begin := bytesIn()
			interrupt := i == 1 || i == batches
			broken := false
			deadline := time.Now().Add(4 * time.Minute)
			for {
				if _, e := os.Stat(file); e == nil {
					break
				}
				if interrupt && !broken && bytesIn()-begin > n/3 {
					engine.Close()
					before := bytesIn() - begin
					time.Sleep(3 * time.Second)
					engine = start()
					broken = true
					fmt.Println("RESTART receiver after bytes", before)
				}
				if time.Now().After(deadline) {
					on, conn, e := engine.Status(remote)
					panic(fmt.Sprint("receive timeout ", on, conn, e))
				}
				time.Sleep(30 * time.Millisecond)
			}
			if interrupt {
				wire := bytesIn() - begin
				fmt.Println("RESUME wire bytes", wire)
				if !broken || wire > n*125/100 {
					panic("resume not established")
				}
			}
			must(folderpack.Restore(ctx, file, "/data/restored", "", nil))
			if check("/data/restored/src/sample.mp4") != expected {
				panic("SHA-256 mismatch")
			}
			must(os.RemoveAll("/data/restored"))
			fmt.Fprintln(c, i)
		}
		fmt.Printf("verified %d GB\n", i)
	}
	if !sender {
		if bytesIn()-startBytes < batches*n {
			panic("insufficient wire bytes")
		}
		fmt.Printf("PASS RESTORED %d BYTES SHA256 after two interruptions, wire bytes %d\n", batches*n, bytesIn()-startBytes)
	}
}
