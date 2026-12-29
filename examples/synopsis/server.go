package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
)

//go:embed web/*
var webFS embed.FS

// NewServerHandler constructs the HTTP handler serving both the REST correlation API
// and the embedded Attack Kill-Chain Synopsis visualization UI.
func NewServerHandler(correlator *Correlator) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /api/scenarios", func(w http.ResponseWriter, _ *http.Request) {
		all := BuiltinScenarios()
		summaries := make([]ScenarioSummary, 0, len(all))
		for _, sc := range all {
			summaries = append(summaries, ScenarioSummary{
				ID:          sc.ID,
				Name:        sc.Name,
				Subtitle:    sc.Subtitle,
				Description: sc.Description,
				Severity:    sc.Severity,
				TargetName:  sc.Target.Hostname,
				TargetIP:    sc.Target.IP,
				EventCount:  len(sc.Events),
			})
		}
		writeJSON(w, http.StatusOK, summaries)
	})

	mux.HandleFunc("GET /api/scenarios/{id}/synopsis", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		sc, ok := FindScenario(id)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "scenario not found"})
			return
		}

		totalEvents := len(sc.Events)
		if maxSeqRaw := strings.TrimSpace(r.URL.Query().Get("maxSeq")); maxSeqRaw != "" {
			maxSeq, err := strconv.Atoi(maxSeqRaw)
			if err != nil || maxSeq < 1 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "maxSeq must be a positive integer"})
				return
			}
			filtered := make([]NetworkEvent, 0, len(sc.Events))
			for _, ev := range sc.Events {
				if ev.Seq <= maxSeq {
					filtered = append(filtered, ev)
				}
			}
			if len(filtered) == 0 && len(sc.Events) > 0 {
				filtered = append(filtered, sc.Events[0])
			}
			sc.Events = filtered
		}

		synopsis, err := correlator.Analyze(r.Context(), sc)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		synopsis.TotalScenarioSeq = totalEvents
		writeJSON(w, http.StatusOK, synopsis)
	})

	mux.HandleFunc("POST /api/analyze", func(w http.ResponseWriter, r *http.Request) {
		var input ScenarioInput
		r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON payload: " + err.Error()})
			return
		}
		if len(input.Events) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "events array must not be empty"})
			return
		}
		if input.Target.Hostname == "" {
			input.Target.Hostname = "monitored-host"
		}
		if input.Target.IP == "" {
			input.Target.IP = "10.0.0.10"
		}
		synopsis, err := correlator.Analyze(r.Context(), input)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, synopsis)
	})

	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(sub))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r)
	})

	return mux
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
