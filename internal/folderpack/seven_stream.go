package folderpack

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
)

var errSevenOrder = errors.New("7-Zip did not confirm extraction order")

// sevenTrace keeps the diagnostic channel bounded even for malformed archives.
type sevenTrace struct {
	data     bytes.Buffer
	limit    int
	overflow bool
}

func (t *sevenTrace) Write(p []byte) (int, error) {
	if len(p) > t.limit-t.data.Len() {
		t.overflow = true
	}
	if !t.overflow {
		t.data.Write(p)
	}
	return len(p), nil
}

func (t *sevenTrace) matches(entries []entry) bool {
	if t.overflow {
		return false
	}
	i := 0
	for line := range strings.SplitSeq(t.data.String(), "\n") {
		name, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "- ")
		if !ok {
			continue
		}
		if i >= len(entries) {
			return false
		}
		want := entries[i].Name
		if entries[i].Dir {
			want += "/"
		}
		if filepath.ToSlash(name) != want {
			return false
		}
		i++
	}
	return i == len(entries)
}

type sevenStream struct {
	pipe  io.ReadCloser
	cmd   *exec.Cmd
	trace sevenTrace
}

func startSevenStream(ctx context.Context, file string, entries []entry) (*sevenStream, error) {
	s := &sevenStream{}
	s.trace.limit = 64 << 10
	for _, e := range entries {
		if !e.Dir && e.Size > 0 && len(e.crc) != 8 {
			return nil, errSevenOrder
		}
		s.trace.limit += len(e.Name) + 6
	}
	// Probe diagnostic switches before attempting extraction on older builds.
	probe, err := sevenCommand(ctx, "i", "-bb1", "-bso2", "-bsp0", "-sccUTF-8")
	if err != nil {
		return nil, err
	}
	if err = probe.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errSevenOrder
	}
	cmd, err := sevenCommand(ctx, "x", "-so", "-spd", "-y", "-bb1", "-bso2", "-bsp0", "-sccUTF-8", "--", file)
	if err != nil {
		return nil, err
	}
	cmd.Stderr = &s.trace
	s.cmd = cmd
	s.pipe, err = cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *sevenStream) close() {
	if s.cmd != nil {
		s.pipe.Close()
		s.cmd.Process.Kill()
		s.cmd.Wait()
		s.cmd = nil
	}
}

func (s *sevenStream) copy(ctx context.Context, e entry, w io.Writer) error {
	h := crc32.NewIEEE()
	if err := copyStream(ctx, io.MultiWriter(w, h), io.LimitReader(s.pipe, e.Size), e.Size, nil); err != nil {
		return err
	}
	if !(e.Size == 0 && e.crc == "") && fmt.Sprintf("%08X", h.Sum32()) != e.crc {
		return errors.New("7-Zip CRC mismatch")
	}
	return nil
}

// Only a complete, successful process with an exact name sequence may
// publish the staged tree. The command never writes paths to disk.
func (s *sevenStream) finish(entries []entry) error {
	var extra [1]byte
	if n, err := s.pipe.Read(extra[:]); n != 0 || err != io.EOF {
		return errors.New("unexpected 7-Zip output")
	}
	err := s.cmd.Wait()
	s.cmd = nil
	if err != nil {
		return err
	}
	if !s.trace.matches(entries) {
		return errSevenOrder
	}
	return nil
}
