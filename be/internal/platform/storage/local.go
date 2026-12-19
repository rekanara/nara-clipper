// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package storage

// Local backend: objects are files under Config.Dir, for the desktop app and
// single-machine installs without MinIO (PRD 4.18 "penyimpanan lokal").
// Signed URLs point at the file server below (Store.Handler), which runs on
// its own listener: plain net/http streams large bodies and serves ranges,
// and the API's body limit and timeouts stay as they are.
//
// Layout: <dir>/<key> for objects, <dir>/.multipart/<uploadID>/{key,<n>-<sha256hex>}
// for open multipart uploads, <dir>/.tmp for writes in progress.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	multipartDir = ".multipart"
	tmpDir       = ".tmp"
)

var errBadKey = errors.New("storage: bad key")

// validKey refuses anything that could leave the storage dir or reach its
// bookkeeping folders. Keys come from Key(), so this only trips on forgery.
func validKey(key string) bool {
	return key != "" && !strings.HasPrefix(key, ".") && !strings.ContainsAny(key, "\\\x00") &&
		path.Clean("/"+key) == "/"+key
}

func (s *Store) file(key string) (string, error) {
	if !validKey(key) {
		return "", errBadKey
	}
	return filepath.Join(s.dir, filepath.FromSlash(key)), nil
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// writeAtomic streams r into <dir>/.tmp, then renames it onto dst, so a reader
// never sees half a file. It returns the size and SHA-256 of what was written.
func (s *Store) writeAtomic(dst string, r io.Reader) (int64, []byte, error) {
	tmp := filepath.Join(s.dir, tmpDir)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return 0, nil, err
	}
	f, err := os.CreateTemp(tmp, "w-*")
	if err != nil {
		return 0, nil, err
	}
	defer os.Remove(f.Name()) // no-op after a successful rename
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return n, nil, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return n, nil, err
	}
	return n, h.Sum(nil), os.Rename(f.Name(), dst)
}

func (s *Store) lPut(key string, r io.Reader) error {
	p, err := s.file(key)
	if err != nil {
		return err
	}
	_, _, err = s.writeAtomic(p, r)
	return err
}

func (s *Store) lRemove(key string) error {
	p, err := s.file(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) lStat(key string) (int64, error) {
	p, err := s.file(key)
	if err != nil {
		return 0, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

func (s *Store) lObjects(prefix string) ([]Object, error) {
	var out []Object
	err := filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		rel, _ := filepath.Rel(s.dir, p)
		key := filepath.ToSlash(rel)
		if d.IsDir() {
			// Skip bookkeeping and any folder that cannot hold a match.
			if key != "." && (strings.HasPrefix(key, ".") || !(strings.HasPrefix(key+"/", prefix) || strings.HasPrefix(prefix, key+"/"))) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasPrefix(key, prefix) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, Object{Key: key, Size: fi.Size(), Modified: fi.ModTime()})
		return nil
	})
	return out, err
}

// --- multipart ---

var uploadIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (s *Store) uploadDir(uploadID string) (string, error) {
	if !uploadIDRe.MatchString(uploadID) {
		return "", errors.New("storage: bad upload id")
	}
	return filepath.Join(s.dir, multipartDir, uploadID), nil
}

func (s *Store) lStartMultipart(key string) (string, error) {
	if !validKey(key) {
		return "", errBadKey
	}
	id := randomID()
	d, _ := s.uploadDir(id)
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	return id, os.WriteFile(filepath.Join(d, "key"), []byte(key), 0o600)
}

// openUpload checks that uploadID exists and belongs to key.
func (s *Store) openUpload(key, uploadID string) (string, error) {
	d, err := s.uploadDir(uploadID)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(d, "key"))
	if err != nil {
		return "", fmt.Errorf("storage: no such upload: %w", err)
	}
	if string(b) != key {
		return "", errors.New("storage: upload belongs to another key")
	}
	return d, nil
}

func (s *Store) lParts(key, uploadID string) ([]Part, error) {
	d, err := s.openUpload(key, uploadID)
	if err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(d)
	if err != nil {
		return nil, err
	}
	var out []Part
	for _, e := range ents {
		num, sha, ok := strings.Cut(e.Name(), "-")
		n, err := strconv.Atoi(num)
		sum, herr := hex.DecodeString(sha)
		if !ok || err != nil || herr != nil || len(sum) != 32 {
			continue // "key", or a part being written
		}
		fi, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, Part{Number: n, Size: fi.Size(), ETag: sha, SHA256: base64.StdEncoding.EncodeToString(sum)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

// lPutPart stores part n only if its bytes hash to sha256Hex, like S3 does
// with x-amz-checksum-sha256. A re-sent part replaces the old one.
func (s *Store) lPutPart(key, uploadID string, n int, sha256Hex string, r io.Reader) error {
	d, err := s.openUpload(key, uploadID)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(d, "part-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sha256Hex {
		return errChecksum
	}
	old, _ := filepath.Glob(filepath.Join(d, strconv.Itoa(n)+"-*"))
	for _, o := range old {
		_ = os.Remove(o)
	}
	return os.Rename(f.Name(), filepath.Join(d, strconv.Itoa(n)+"-"+sha256Hex))
}

var errChecksum = errors.New("storage: part checksum mismatch")

func (s *Store) lCompleteMultipart(key, uploadID string, parts []Part) error {
	d, err := s.openUpload(key, uploadID)
	if err != nil {
		return err
	}
	dst, err := s.file(key)
	if err != nil {
		return err
	}
	files := make([]*os.File, 0, len(parts))
	closeAll := func() {
		for _, f := range files {
			f.Close()
		}
	}
	defer closeAll()
	readers := make([]io.Reader, 0, len(parts))
	for _, p := range parts {
		f, err := os.Open(filepath.Join(d, strconv.Itoa(p.Number)+"-"+p.ETag))
		if err != nil {
			return fmt.Errorf("storage: part %d: %w", p.Number, err)
		}
		files = append(files, f)
		readers = append(readers, f)
	}
	if _, _, err := s.writeAtomic(dst, io.MultiReader(readers...)); err != nil {
		return err
	}
	closeAll() // Windows cannot delete open files
	files = nil
	return os.RemoveAll(d)
}

func (s *Store) lAbortMultipart(uploadID string) error {
	d, err := s.uploadDir(uploadID)
	if err != nil {
		return err
	}
	return os.RemoveAll(d)
}

func (s *Store) lPendingMultiparts(prefix string) ([]Pending, error) {
	ents, err := os.ReadDir(filepath.Join(s.dir, multipartDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Pending
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(s.dir, multipartDir, e.Name(), "key"))
		if err != nil || !strings.HasPrefix(string(b), prefix) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Pending{Key: string(b), UploadID: e.Name(), Started: fi.ModTime()})
	}
	return out, nil
}

// --- signed URLs ---

// sign covers the method, the key and every query parameter but sig, so a
// URL cannot be reused for another object, part or verb.
func (s *Store) sign(method, key string, q url.Values) string {
	m := hmac.New(sha256.New, s.signKey)
	m.Write([]byte(method + "\n" + key + "\n" + q.Encode()))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Store) signedURL(method, key string, q url.Values, ttl time.Duration) (string, error) {
	if !validKey(key) {
		return "", errBadKey
	}
	q.Set("exp", strconv.FormatInt(time.Now().Add(ttl).Unix(), 10))
	q.Set("sig", s.sign(method, key, q))
	return s.publicBase + "/" + (&url.URL{Path: key}).EscapedPath() + "?" + q.Encode(), nil
}

// verify checks sig and exp; it returns the query without them on success.
func (s *Store) verify(method, key string, q url.Values) bool {
	sig := q.Get("sig")
	q.Del("sig")
	exp, err := strconv.ParseInt(q.Get("exp"), 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(s.sign(method, key, q)))
}

func contentDisposition(name string) string {
	ascii := regexp.MustCompile(`[^\x20-\x7E]+|"`).ReplaceAllString(name, "_")
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, url.PathEscape(name))
}

// Handler serves the local backend: GET of public keys, and GET/PUT of
// signed URLs (whole objects and multipart parts). Signed URLs are the only
// credential, as with S3, so CORS allows any origin without cookies.
func (s *Store) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, PUT")
			w.Header().Set("Access-Control-Allow-Headers", "*")
			w.Header().Set("Access-Control-Max-Age", "3600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/")
		p, err := s.file(key)
		if err != nil {
			http.Error(w, "bad key", http.StatusBadRequest)
			return
		}
		q := r.URL.Query()
		method := r.Method
		if method == http.MethodHead {
			method = http.MethodGet
		}
		signed := q.Get("sig") != "" && s.verify(method, key, q)
		switch {
		case method == http.MethodGet && (signed || IsPublic(key)):
			f, err := os.Open(p)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			fi, err := f.Stat()
			if err != nil || fi.IsDir() {
				http.NotFound(w, r)
				return
			}
			if dl := q.Get("dl"); signed && dl != "" {
				w.Header().Set("Content-Disposition", contentDisposition(dl))
			}
			http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
		case method == http.MethodPut && signed && q.Get("upload") != "":
			n, _ := strconv.Atoi(q.Get("part"))
			switch err := s.lPutPart(key, q.Get("upload"), n, q.Get("sha"), r.Body); {
			case errors.Is(err, errChecksum):
				http.Error(w, "checksum mismatch", http.StatusBadRequest)
			case err != nil:
				http.Error(w, "upload failed", http.StatusInternalServerError)
			default:
				w.WriteHeader(http.StatusOK)
			}
		case method == http.MethodPut && signed:
			if err := s.lPut(key, r.Body); err != nil {
				http.Error(w, "upload failed", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			http.Error(w, "forbidden", http.StatusForbidden)
		}
	})
}

// Serve runs the local file server on addr until ctx ends. It returns nil at
// once for an S3 store, which needs no server of its own.
func (s *Store) Serve(ctx context.Context, addr string) error {
	if !s.Local() {
		return nil
	}
	// No read/write timeout: a clip or a work.mp4 can take minutes to move.
	srv := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
