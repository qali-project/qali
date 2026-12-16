package httpapi

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/httpserver"
	"github.com/qali-project/qali/internal/platform/httpserver/openapi"
	"github.com/qali-project/qali/internal/repository/app"
)

func filterValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func (h *Handler) ListReports(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, params openapi.ListReportsParams) {
	out, err := h.svc.Reports(r.Context(), planning(r, ws, p), filterValue(params.Source), filterValue(params.State), page(params.Limit, params.Cursor), false)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpserver.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) ExportReports(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, params openapi.ExportReportsParams) {
	out, err := h.svc.Reports(r.Context(), planning(r, ws, p), filterValue(params.Source), filterValue(params.State), page(params.Limit, params.Cursor), true)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="run-reports.csv"`)
	if out.NextCursor != nil {
		w.Header().Set("X-Next-Cursor", *out.NextCursor)
	}
	_, _ = w.Write(reportCSV(out.Items))
}

func spreadsheetText(name string) string {
	clean := strings.TrimLeftFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
	if strings.IndexAny(clean, "=+-@＝＋－＠") == 0 || strings.HasPrefix(name, "\t") || strings.HasPrefix(name, "\r") || strings.HasPrefix(name, "\n") {
		return "'" + name
	}
	return name
}

func nullableNumber[T int | int64](n *T) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(int64(*n), 10)
}

func reportCSV(items []app.RunReport) []byte {
	records := [][]string{{"id", "name", "createdAt", "source", "state", "total", "passed", "failed", "blocked", "skipped", "untested", "progressBp", "passRateBp", "durationMs", "elapsedMs", "manual", "automated", "retryCount", "defects"}}
	n := strconv.Itoa
	for _, v := range items {
		records = append(records, []string{v.ID.String(), spreadsheetText(v.Name), v.CreatedAt.Format(time.RFC3339Nano), v.Source, v.State, n(v.Total), n(v.Passed), n(v.Failed), n(v.Blocked), n(v.Skipped), n(v.Untested), nullableNumber(v.Progress), nullableNumber(v.PassRate), strconv.FormatInt(v.DurationMS, 10), nullableNumber(v.ElapsedMS), n(v.Manual), n(v.Automated), n(v.RetryCount), n(v.Defects)})
	}
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	writer.UseCRLF = true
	_ = writer.WriteAll(records) // bytes.Buffer writes never return an error.
	return buf.Bytes()
}
