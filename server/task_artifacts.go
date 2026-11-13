package server

import (
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"database/sql"
	"io"
	"unicode/utf8"
)

func (s *Server) listTaskArtifacts(w http.ResponseWriter, r *http.Request) {
	task, ok := s.m.Task(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	taskID, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil || taskID <= 0 {
		writeErr(w, http.StatusBadRequest, "bad task id")
		return
	}
	findingID, _ := strconv.ParseInt(r.URL.Query().Get("finding_id"), 10, 64)
	if findingID < 0 {
		writeErr(w, http.StatusBadRequest, "bad finding_id")
		return
	}
	items, err := s.evidenceStore().ListTaskArtifacts(r.Context(), taskID, findingID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to list task artifacts")
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, artifact := range items {
		out = append(out, map[string]any{
			"id": artifact.ID, "task_id": artifact.TaskID, "finding_id": artifact.FindingID,
			"name": artifact.Name, "kind": artifact.Kind, "media_type": artifact.MediaType,
			"size_bytes": artifact.SizeBytes, "sha256": artifact.SHA256, "source_url": artifact.SourceURL,
			"note": artifact.Note, "created_at": artifact.CreatedAt,
			"download_url": "/api/artifacts/" + strconv.FormatInt(artifact.ID, 10) + "/download",
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) downloadTaskArtifact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad artifact id")
		return
	}
	f, artifact, err := s.evidenceStore().OpenTaskArtifact(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "artifact not found")
		} else {
			writeErr(w, http.StatusInternalServerError, "artifact integrity check failed")
		}
		return
	}
	defer f.Close()
	filename := strings.ReplaceAll(artifact.Name, "\r", "")
	filename = strings.ReplaceAll(filename, "\n", "")
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, artifact.Name, artifact.CreatedAt, f)
}

func (s *Server) previewTaskArtifact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad artifact id")
		return
	}
	f, artifact, err := s.evidenceStore().OpenTaskArtifact(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "artifact not found")
		} else {
			writeErr(w, http.StatusInternalServerError, "artifact integrity check failed")
		}
		return
	}
	defer f.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if artifact.Kind == "image" {
		sample := make([]byte, 512)
		n, _ := f.Read(sample)
		contentType := http.DetectContentType(sample[:n])
		if contentType != "image/png" && contentType != "image/jpeg" && contentType != "image/gif" && contentType != "image/webp" {
			writeErr(w, http.StatusUnsupportedMediaType, "unsupported image preview")
			return
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			writeErr(w, http.StatusInternalServerError, "artifact preview failed")
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", "inline")
		http.ServeContent(w, r, artifact.Name, artifact.CreatedAt, f)
		return
	}
	if artifact.Kind != "data" && artifact.Kind != "log" && artifact.Kind != "html" {
		writeErr(w, http.StatusUnsupportedMediaType, "preview is unavailable for this artifact type")
		return
	}
	const maxPreviewBytes = 2 << 20
	if artifact.SizeBytes > maxPreviewBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "text preview is limited to 2 MiB")
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPreviewBytes+1))
	if err != nil || len(data) > maxPreviewBytes || !utf8.Valid(data) {
		writeErr(w, http.StatusUnsupportedMediaType, "artifact is not a supported text file")
		return
	}
	for _, b := range data {
		if b == 0 {
			writeErr(w, http.StatusUnsupportedMediaType, "artifact is not a supported text file")
			return
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "inline")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) deleteTaskArtifact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad artifact id")
		return
	}
	err := s.evidenceStore().DeleteTaskArtifact(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "artifact not found")
		} else {
			writeErr(w, http.StatusInternalServerError, "failed to delete artifact")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) autoBindTaskArtifacts(w http.ResponseWriter, r *http.Request) {
	task, ok := s.m.Task(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	taskID, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil || taskID <= 0 {
		writeErr(w, http.StatusBadRequest, "bad task id")
		return
	}
	bound, err := s.evidenceStore().AutoBindTaskArtifacts(r.Context(), taskID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to auto-bind task artifacts")
		return
	}
	items, err := s.evidenceStore().ListTaskArtifacts(r.Context(), taskID, 0)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to list task artifacts")
		return
	}
	skipped := 0
	for _, item := range items {
		if item.FindingID == nil && (item.Kind == "data" || item.Kind == "log") {
			skipped++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"bound": bound, "skipped": skipped})
}
