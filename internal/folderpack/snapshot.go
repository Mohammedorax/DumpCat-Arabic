package folderpack

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
)

const blockSize = 4 << 20
const maxManifest = 512 << 20

type block struct {
	ID   string
	Hash string
	Size int
}
type index struct {
	Files    []entry
	Identity string `json:",omitempty"`
}
type envelope struct {
	Version   int
	Objects   []string
	Encrypted bool
	Body      []byte
	Checksum  string
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

var hashName = regexp.MustCompile(`^[a-f0-9]{64}$`)

func object(dest, id string) string { return filepath.Join(dest, "objects", id+".dcchunk") }
func wrap(data []byte, to age.Recipient) ([]byte, error) {
	var b bytes.Buffer
	w, err := age.Encrypt(&b, to)
	if err != nil {
		return nil, err
	}
	if _, err = w.Write(data); err != nil {
		return nil, err
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func unpack(file string) (envelope, error) {
	var env envelope
	f, err := os.Open(file)
	if err != nil {
		return env, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, maxManifest))
	if err = d.Decode(&env); err != nil {
		return env, err
	}
	if env.Version != 1 || digest(env.Body) != env.Checksum || d.Decode(new(any)) != io.EOF {
		return env, errors.New("فهرس النسخة تالف")
	}
	for _, id := range env.Objects {
		if !hashName.MatchString(id) {
			return env, errors.New("معرّف غير صالح")
		}
	}
	return env, nil
}

func ids(entries []entry) []string {
	all := map[string]bool{}
	var out []string
	for _, e := range entries {
		for _, b := range e.Blocks {
			if !all[b.ID] {
				out = append(out, b.ID)
				all[b.ID] = true
			}
		}
	}
	slices.Sort(out)
	return out
}

// A guard and the immediately following backup can share the already
// decrypted index within one Backup call. Never keep keys across calls.
type checkedSnapshot struct {
	file, password string
	checksum       string
	objects        []string
	files          []entry
	key            *age.X25519Identity
}

func decode(file, password string) ([]entry, *age.X25519Identity, error) {
	return decodeSnapshot(file, password, nil)
}

func decodeSnapshot(file, password string, guard *checkedSnapshot) ([]entry, *age.X25519Identity, error) {
	env, err := unpack(file)
	if err != nil {
		return nil, nil, err
	}
	// unpack reopens the file and verifies the digest of the actual bytes.
	if guard != nil && guard.key != nil && guard.file == file && guard.password == password &&
		env.Encrypted && guard.checksum == env.Checksum && slices.Equal(guard.objects, env.Objects) {
		return guard.files, guard.key, nil
	}
	body := env.Body
	if env.Encrypted {
		id, err := age.NewScryptIdentity(password)
		if err != nil {
			return nil, nil, err
		}
		id.SetMaxWorkFactor(18)
		r, err := age.Decrypt(bytes.NewReader(body), id)
		if err != nil {
			return nil, nil, errors.New("تحقق من كلمة المرور أو سلامة الفهرس")
		}
		body, err = io.ReadAll(r)
		if err != nil {
			return nil, nil, err
		}
	}
	var data index
	if err = json.Unmarshal(body, &data); err != nil {
		return nil, nil, err
	}
	var key *age.X25519Identity
	if env.Encrypted {
		key, err = age.ParseX25519Identity(data.Identity)
		if err != nil {
			return nil, nil, err
		}
	}
	if len(data.Files) == 0 || !slices.Equal(ids(data.Files), env.Objects) {
		return nil, nil, errors.New("فهرس الأجزاء غير متطابق")
	}
	for _, e := range data.Files {
		if !validName(e.Name) || (!e.Dir && !hashName.MatchString(e.Hash)) {
			return nil, nil, errors.New("ملف غير صالح")
		}
		var total int64
		for _, b := range e.Blocks {
			if !hashName.MatchString(b.Hash) || b.Size <= 0 || b.Size > blockSize {
				return nil, nil, errors.New("بيانات غير صالحة")
			}
			total += int64(b.Size)
		}
		if total != e.Size {
			return nil, nil, errors.New("حجم الملف غير متطابق")
		}
	}
	if guard != nil && key != nil {
		*guard = checkedSnapshot{file: file, password: password, checksum: env.Checksum, objects: env.Objects, files: data.Files, key: key}
	}
	return data.Files, key, nil
}

// Files returns payloads first and the commit manifest last. It never needs
// the encryption password. The remote receiver must also validate all IDs.
func Files(file string) ([]string, error) {
	return snapshotFiles(file, nil)
}

// checked is scoped to a single retention pass with no possible removals.
// Keep opening and validating every manifest, even when objects are shared.
func snapshotFiles(file string, checked map[string]bool) ([]string, error) {
	p, err := cleanPath(file)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("ملف غير صالح")
	}
	var out []string
	switch filepath.Ext(p) {
	case ".vol":
		_, out, err = readVolumes(p)
		if err != nil {
			return nil, err
		}
	case ".zip", ".7z":
	case ".dcsnap":
		env, err := unpack(p)
		if err != nil {
			return nil, err
		}
		dest := filepath.Dir(p)
		if _, err = cleanPath(filepath.Join(dest, "objects")); err != nil {
			return nil, err
		}
		for _, id := range env.Objects {
			op := object(dest, id)
			if checked[op] {
				continue
			}
			fi, err := os.Lstat(op)
			if err != nil {
				return nil, err
			}
			if !fi.Mode().IsRegular() {
				return nil, errors.New("جزء غير صالح")
			}
			out = append(out, op)
		}
	default:
		return nil, errors.New("صيغة غير مدعومة")
	}
	return append(out, p), nil
}

func checkedObjectSize(file string) (int64, error) {
	fi, err := os.Lstat(file)
	if err != nil {
		return 0, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > blockSize*2 {
		return 0, errors.New("جزء غير صالح")
	}
	return fi.Size(), nil
}

// Backup only needs to verify the stored digest. Stream the object without
// retaining compressed bytes that only restore needs to decode.
func verifyObject(file, id string) error {
	size, err := checkedObjectSize(file)
	if err != nil {
		return err
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.CopyBuffer(h, io.LimitReader(f, blockSize*2+1), make([]byte, min(size+1, 32<<10)))
	if err != nil {
		return err
	}
	if n > blockSize*2 || fmt.Sprintf("%x", h.Sum(nil)) != id {
		return errors.New("بصمة الجزء غير متطابقة")
	}
	return nil
}

func readObject(file, id string) ([]byte, error) {
	if _, err := checkedObjectSize(file); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if digest(data) != id {
		return nil, errors.New("بصمة الجزء غير متطابقة")
	}
	return data, nil
}
func restoreBlocks(ctx context.Context, file string, e entry, key *age.X25519Identity, w io.Writer) error {
	if len(e.Blocks) == 0 {
		return nil
	}
	dest := filepath.Dir(file)
	if _, err := cleanPath(filepath.Join(dest, "objects")); err != nil {
		return err
	}
	dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(blockSize*2), zstd.WithDecodeAllCapLimit(true))
	if err != nil {
		return err
	}
	defer dec.Close()
	var buf []byte
	for _, b := range e.Blocks {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		blob, err := readObject(object(dest, b.ID), b.ID)
		if err != nil {
			return err
		}
		if key != nil {
			r, err := age.Decrypt(bytes.NewReader(blob), key)
			if err != nil {
				return err
			}
			blob, err = io.ReadAll(r)
			if err != nil {
				return err
			}
		}
		if cap(buf) < b.Size {
			buf = make([]byte, 0, b.Size)
		}
		buf, err = dec.DecodeAll(blob, buf[:0:b.Size])
		if err != nil {
			return err
		}
		if len(buf) != b.Size || digest(buf) != b.Hash {
			return errors.New("الجزء المستعاد غير متطابق")
		}
		if _, err = w.Write(buf); err != nil {
			return err
		}
	}
	return nil
}

// Reuse the previous per-repository data key only after decrypting the index.
// Each object is independently encrypted and can be restored in isolation.
func backupSnapshot(ctx context.Context, o Options, files []entry, p *progress, file string, guard *checkedSnapshot) error {
	dir, err := cleanPath(filepath.Join(o.Dest, "objects"))
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	var key *age.X25519Identity
	known := map[string]block{}
	list, err := snapshots(o.Dest)
	if err != nil {
		return err
	}
	for _, prev := range list {
		if filepath.Ext(prev) != ".dcsnap" {
			continue
		}
		var checked *checkedSnapshot
		if prev == o.Baseline {
			checked = guard
		}
		prior, id, err := decodeSnapshot(prev, o.Password, checked)
		if err == nil && (id != nil) == (o.Password != "") {
			key = id
			for _, e := range prior {
				for _, v := range e.Blocks {
					known[v.Hash] = v
				}
			}
		}
		break
	}
	*guard = checkedSnapshot{}
	if key == nil && o.Password != "" {
		key, err = age.GenerateX25519Identity()
		if err != nil {
			return err
		}
	}
	c := chunker{key: key, known: known, verified: map[string]bool{}, dest: o.Dest, level: o.Level}
	if err := c.store(ctx, files, p, o.Threads); err != nil {
		return err
	}
	body := index{Files: files}
	if key != nil {
		body.Identity = key.String()
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if key != nil {
		recipient, err := age.NewScryptRecipient(o.Password)
		if err != nil {
			return err
		}
		data, err = wrap(data, recipient)
		if err != nil {
			return err
		}
	}
	env := envelope{Version: 1, Objects: ids(files), Encrypted: key != nil, Body: data, Checksum: digest(data)}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return atomicFile(file, func(out *os.File) error {
		if err := json.NewEncoder(out).Encode(env); err != nil {
			return err
		}
		n, err := out.Seek(0, io.SeekCurrent)
		if err == nil && n >= maxManifest {
			return errors.New("فهرس كبير جدًا")
		}
		return err
	})
}

type chunker struct {
	key      *age.X25519Identity
	dest     string
	known    map[string]block
	verified map[string]bool
	mu       sync.Mutex
	level    int
}

func (c *chunker) save(enc *zstd.Encoder, raw []byte) (block, error) {
	hash := digest(raw)
	c.mu.Lock()
	prior, ok := c.known[hash]
	verified := c.verified[hash]
	c.mu.Unlock()
	if ok {
		if !verified {
			if err := verifyObject(object(c.dest, prior.ID), prior.ID); err != nil {
				return block{}, err
			}
			c.mu.Lock()
			c.verified[hash] = true
			c.mu.Unlock()
		}
		return prior, nil
	}
	buf := enc.EncodeAll(raw, nil)
	if c.key != nil {
		var err error
		buf, err = wrap(buf, c.key.Recipient())
		if err != nil {
			return block{}, err
		}
	}
	b := block{ID: digest(buf), Hash: hash, Size: len(raw)}
	c.mu.Lock()
	defer c.mu.Unlock()
	if prior, ok = c.known[hash]; ok {
		return prior, nil
	}
	target := object(c.dest, b.ID)
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		if err := atomicFile(target, func(f *os.File) error { _, err := f.Write(buf); return err }); err != nil {
			return block{}, err
		}
	}
	if err := verifyObject(target, b.ID); err != nil {
		return block{}, err
	}
	c.known[hash] = b
	c.verified[hash] = true
	return b, nil
}

// A bounded buffer pool limits uncompressed memory regardless of file size.
// A job always writes one slot of a preallocated block list.
func (c *chunker) store(ctx context.Context, files []entry, p *progress, workers int) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	type work struct {
		buf []byte
		out *block
	}
	queue := make(chan work)
	// A short snapshot may never need a full block or a full queue.
	// Bound the pool by the number and largest size of actual chunks.
	var count, capacity int
	for _, file := range files {
		if file.Dir || file.Size <= 0 {
			continue
		}
		capacity = max(capacity, int(min(file.Size, blockSize)))
		count += int(min(1+(file.Size-1)/blockSize, int64(workers+1-count)))
		if count == workers+1 && capacity == blockSize {
			break
		}
	}
	free := make(chan []byte, count)
	for range count {
		free <- make([]byte, capacity)
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(min(9, max(1, c.level)))), zstd.WithWindowSize(blockSize))
			if err != nil {
				cancel(err)
				return
			}
			defer enc.Close()
			for job := range queue {
				b, err := c.save(enc, job.buf)
				if err != nil {
					cancel(err)
					return
				}
				*job.out = b
				free <- job.buf[:cap(job.buf)]
			}
		}()
	}
	for i := range files {
		if ctx.Err() != nil {
			break
		}
		e := &files[i]
		if e.Dir {
			continue
		}
		err := e.read(func(f *os.File) error {
			h := sha256.New()
			e.Blocks = make([]block, (e.Size+blockSize-1)/blockSize)
			remain := e.Size
			for j := range e.Blocks {
				var buf []byte
				select {
				case <-ctx.Done():
					return context.Cause(ctx)
				case buf = <-free:
				}
				buf = buf[:min(remain, blockSize)]
				if _, err := io.ReadFull(f, buf); err != nil {
					return err
				}
				h.Write(buf)
				select {
				case <-ctx.Done():
					return context.Cause(ctx)
				case queue <- work{buf, &e.Blocks[j]}:
				}
				remain -= int64(len(buf))
				p.advance(int64(len(buf)))
			}
			e.Hash = fmt.Sprintf("%x", h.Sum(nil))
			return nil
		})
		if err != nil {
			cancel(err)
			break
		}
	}
	close(queue)
	wg.Wait()
	return context.Cause(ctx)
}
