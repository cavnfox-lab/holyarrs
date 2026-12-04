package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// ReadPath also takes an uploaded backup file as its raw body, which may
// be larger than other API bodies (the server's own body limit skips it).
const ReadPath = "/api/v1/migrate/read"

// readUpload takes one backup file sent from the browser (a backup zip, or
// one database or settings file) as the raw body, with ?kind= and ?name=
// (the file's own name, which says what a single file is). It is kept in a
// private temporary folder under that name, read exactly like a typed
// backup path, and deleted when the read ends. Like the arr apps' own
// restore, nothing has to be copied next to the HolyArrs container first.
func (h *Handlers) readUpload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := Kind(q.Get("kind"))
	name := uploadName(q.Get("name"))
	if !ValidKind(kind) || name == "" {
		webserver.Fail(w, http.StatusBadRequest, "send the app as ?kind= and the backup file's name as ?name=")
		return
	}
	dir, err := os.MkdirTemp("", "holyarrs-upload-*")
	if err != nil {
		webserver.Internal(w, "migrate", err)
		return
	}
	defer os.RemoveAll(dir)
	p := filepath.Join(dir, name)
	if filepath.Dir(p) != filepath.Clean(dir) {
		webserver.Fail(w, http.StatusBadRequest, "send the app as ?kind= and the backup file's name as ?name=")
		return
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		webserver.Internal(w, "migrate", err)
		return
	}
	most := h.Limits.orDefault().MaxFile
	body := &slowRead{r: http.MaxBytesReader(w, r.Body, most), rc: http.NewResponseController(w)}
	_, err = io.Copy(f, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &big):
		webserver.Fail(w, http.StatusRequestEntityTooLarge, ErrTooBig.Error())
		return
	case err != nil:
		webserver.Fail(w, http.StatusBadRequest, "the backup upload did not finish")
		return
	}
	// The rest is the same read as a typed path.
	in, _ := json.Marshal(MigrateSourceInput{Kind: kind, Path: p})
	r.Body = io.NopCloser(bytes.NewReader(in))
	r.ContentLength = int64(len(in))
	r.Header.Set("Content-Type", "application/json")
	h.read(w, r)
}

// uploadName keeps only the base name of the uploaded file; "" when none.
func uploadName(s string) string {
	s = path.Base(strings.ReplaceAll(strings.TrimSpace(s), `\`, "/"))
	if s == "." || s == ".." || s == "/" || strings.ContainsAny(s, "/\x00") {
		return ""
	}
	return s
}

// slowRead moves the read deadline on before every read, as the backup
// restore upload does: the server's read timeout covers the whole request,
// a big backup takes longer than that, and a stalled upload still fails.
type slowRead struct {
	r     io.Reader
	rc    *http.ResponseController
	start time.Time
}

func (d *slowRead) Read(p []byte) (int, error) {
	if d.start.IsZero() {
		d.start = time.Now()
	}
	until := time.Now().Add(60 * time.Second)
	if end := d.start.Add(2 * time.Hour); end.Before(until) {
		until = end
	}
	_ = d.rc.SetReadDeadline(until)
	return d.r.Read(p)
}
