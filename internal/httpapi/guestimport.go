package httpapi

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/xlsx"
)

// MaxImportFile: bytes of an uploaded contacts export.
const MaxImportFile = 10 << 20

// importSlots: imports read at the same time (each can hold some 100 MB
// while reading a large file); more answer busy.
var importSlots = make(chan struct{}, 2)

// importGuests takes CentralPlanner's contacts export (.xlsx, multipart
// field "file") and creates or completes guest records. With ?dry=1 it
// only says what an import would do, with the first contacts as a preview.
func (a *API) importGuests(w http.ResponseWriter, r *http.Request) {
	select {
	case importSlots <- struct{}{}:
		defer func() { <-importSlots }()
	default:
		fail(w, booking.ErrBusy)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxImportFile+1<<20)
	if err := r.ParseMultipartForm(1 << 20); err == nil {
		defer r.MultipartForm.RemoveAll()
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, 413, apiError{Code: "too_large", Message: fmt.Sprintf("files can be at most %d MB", MaxImportFile>>20)})
			return
		}
		bad(w, "send the export as multipart/form-data field \"file\"")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxImportFile+1))
	if err != nil {
		bad(w, "could not read the file")
		return
	}
	if len(data) > MaxImportFile {
		writeJSON(w, 413, apiError{Code: "too_large", Message: fmt.Sprintf("files can be at most %d MB", MaxImportFile>>20)})
		return
	}
	rows, err := xlsx.Read(data)
	switch {
	case errors.Is(err, xlsx.ErrTooLarge):
		writeJSON(w, 413, apiError{Code: "too_large", Message: err.Error()})
		return
	case err != nil:
		writeJSON(w, 400, apiError{Code: "file_type", Message: "send the contacts export as an Excel (.xlsx) file"})
		return
	}
	cs, probs, err := booking.ParseCentralPlanner(rows)
	if err != nil {
		writeJSON(w, 400, apiError{Code: "not_contact_export", Message: err.Error()})
		return
	}
	dry := r.URL.Query().Get("dry") == "1"
	res, err := a.svc.ImportGuests(r.Context(), r.PathValue("venue"), cs, dry)
	if err != nil {
		fail(w, err)
		return
	}
	res.Problems = append(append([]booking.ImportProblem{}, probs...), res.Problems...)
	if len(res.Problems) > 200 {
		res.Problems = res.Problems[:200]
	}
	out := map[string]any{"result": res}
	if dry {
		out["preview"] = cs[:min(len(cs), 5)]
	} else {
		slog.Info("guests imported", "venue", r.PathValue("venue"), "by", actor(r.Context(), engine.Staff), "created", res.Created, "updated", res.Updated, "newsletter", res.Newsletter)
	}
	writeJSON(w, 200, out)
}
