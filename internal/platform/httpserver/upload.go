package httpserver

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// LimitBodyWithUploads raises the cap only for the exact binary-upload routes.
// JSON endpoints retain their smaller cap. Authentication still runs before reads.
func LimitBodyWithUploads(next http.Handler, normal, upload int64) http.Handler {
	if upload <= 0 {
		upload = 10 << 20
	}
	normalHandler := LimitBody(next, normal)
	uploadHandler := LimitBody(next, upload)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
		binary := r.Method == http.MethodPost && len(parts) == 9 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "workspaces" && parts[4] == "projects" &&
			((parts[6] == "test-cases" && parts[8] == "attachments") ||
				(parts[6] == "attempts" && parts[8] == "evidence"))
		if binary {
			for _, i := range []int{3, 5, 7} {
				if _, err := uuid.Parse(parts[i]); err != nil {
					binary = false
					break
				}
			}
		}
		if r.Method == http.MethodPut && len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "automation" && parts[3] == "results" && parts[5] == "artifact" {
			_, err := uuid.Parse(parts[4])
			binary = err == nil
		}
		if binary {
			uploadHandler.ServeHTTP(w, r)
		} else {
			normalHandler.ServeHTTP(w, r)
		}
	})
}
