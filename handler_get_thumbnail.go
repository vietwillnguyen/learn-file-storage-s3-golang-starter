package main

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

func parseDataURL(dataURL string) (contentType string, base64Data string, err error) {
	if !strings.HasPrefix(dataURL, "data:") {
		return "", "", fmt.Errorf("invalid data url")
	}

	// Remove "data:"
	withoutPrefix := strings.TrimPrefix(dataURL, "data:")

	// Split into metadata and data
	parts := strings.SplitN(withoutPrefix, ",", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid data url format")
	}

	// parts[0] = "image/png;base64"
	// parts[1] = "<base64...>"

	meta := parts[0]
	base64Data = parts[1]

	// Get content type (e.g. "image/png")
	metaParts := strings.Split(meta, ";")
	contentType = metaParts[0]

	return contentType, base64Data, nil
}

func (cfg *apiConfig) handlerThumbnailGet(w http.ResponseWriter, r *http.Request) {
	videoIDString := r.PathValue("videoID")
	videoID, err := uuid.Parse(videoIDString)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid video ID", err)
		return
	}

	video, err := cfg.db.GetVideo(videoID)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "Video not found", nil)
		return
	}
	contentType, base64Data, err := parseDataURL(*video.ThumbnailURL)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to parse video URL", nil)
		return
	}
	tn := thumbnail{
		mediaType: contentType,
		data:      []byte(base64Data),
	}

	w.Header().Set("Content-Type", tn.mediaType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(tn.data)))

	_, err = w.Write(tn.data)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error writing response", err)
		return
	}
}
