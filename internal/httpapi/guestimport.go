package httpapi

import (
	"encoding/json"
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
	release, ok := takeImportSlot(w)
	if !ok {
		return
	}
	defer release()
	rows, ok := readImportFile(w, r)
	if !ok {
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

// takeImportSlot: one of the import slots, or busy.
func takeImportSlot(w http.ResponseWriter) (func(), bool) {
	select {
	case importSlots <- struct{}{}:
		return func() { <-importSlots }, true
	default:
		fail(w, booking.ErrBusy)
		return nil, false
	}
}

// readImportFile reads the uploaded export (multipart field "file", an
// .xlsx of at most MaxImportFile) as rows; false after an error answer.
func readImportFile(w http.ResponseWriter, r *http.Request) ([][]string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxImportFile+1<<20)
	if err := r.ParseMultipartForm(1 << 20); err == nil {
		defer r.MultipartForm.RemoveAll()
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, 413, apiError{Code: "too_large", Message: fmt.Sprintf("files can be at most %d MB", MaxImportFile>>20)})
			return nil, false
		}
		bad(w, "send the export as multipart/form-data field \"file\"")
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxImportFile+1))
	if err != nil {
		bad(w, "could not read the file")
		return nil, false
	}
	if len(data) > MaxImportFile {
		writeJSON(w, 413, apiError{Code: "too_large", Message: fmt.Sprintf("files can be at most %d MB", MaxImportFile>>20)})
		return nil, false
	}
	rows, err := xlsx.Read(data)
	switch {
	case errors.Is(err, xlsx.ErrTooLarge):
		writeJSON(w, 413, apiError{Code: "too_large", Message: err.Error()})
		return nil, false
	case err != nil:
		writeJSON(w, 400, apiError{Code: "file_type", Message: "send the export as an Excel (.xlsx) file"})
		return nil, false
	}
	return rows, true
}

// importBookings takes CentralPlanner's bookings export (.xlsx, field
// "file"). Without a mapping it answers the file's areas and tables with
// suggestions; with "mapping" (JSON: areas → offer ids, tables → resource
// ids, "" = skip) it imports, or with ?dry=1 says what would happen.
// Guests get no emails.
func (a *API) importBookings(w http.ResponseWriter, r *http.Request) {
	release, ok := takeImportSlot(w)
	if !ok {
		return
	}
	defer release()
	rows, ok := readImportFile(w, r)
	if !ok {
		return
	}
	bs, bad, err := booking.ParseCentralPlannerBookings(rows)
	if errors.Is(err, booking.ErrNotBookingExport) {
		writeJSON(w, 400, apiError{Code: "not_booking_export", Message: err.Error()})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	venue := r.PathValue("venue")
	scan, err := a.svc.ScanBookingImport(r.Context(), venue, bs)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"scan": scan}
	if raw := r.FormValue("mapping"); raw != "" {
		var m booking.ImportMapping
		if err := json.Unmarshal([]byte(raw), &m); err != nil || len(m.Areas) > 1000 || len(m.Tables) > 5000 {
			writeJSON(w, 400, apiError{Code: "invalid_request", Message: "mapping: {\"areas\": {name: offer id}, \"tables\": {name: resource id}}"})
			return
		}
		dry := r.URL.Query().Get("dry") == "1"
		res, err := a.svc.ImportBookings(r.Context(), venue, bs, m, booking.ImportContactsFromBookings(rows), dry)
		if err != nil {
			fail(w, err)
			return
		}
		res.Failed = append(append([]booking.ImportFailure{}, bad...), res.Failed...)
		out["result"] = res
		if !dry {
			slog.Info("bookings imported", "venue", venue, "by", actor(r.Context(), engine.Staff), "upcoming", res.Upcoming, "history", res.History+res.HistoryOnly, "failed", len(res.Failed))
		}
	} else {
		out["unreadable"] = bad
	}
	writeJSON(w, 200, out)
}
