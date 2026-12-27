package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/scan"
)

// StatusHandler answers GET /api/status with the scanner's counters as JSON.
func StatusHandler(sc *scan.Scanner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(sc.Status.Snapshot())
	}
}

// EventsHandler answers GET /api/events: it keeps the response open and
// sends the counters once a second, as server-sent events.
func EventsHandler(sc *scan.Scanner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		rc := http.NewResponseController(w)

		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			data, err := json.Marshal(sc.Status.Snapshot())
			if err != nil {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", data)
			if err := rc.Flush(); err != nil {
				return // the browser went away
			}

			select {
			case <-r.Context().Done():
				return // the browser closed the page
			case <-ticker.C:
			}
		}
	}
}
