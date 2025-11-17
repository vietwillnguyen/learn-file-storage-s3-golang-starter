package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/bootdotdev/learn-file-storage-s3-golang-starter/internal/auth"
	"github.com/google/uuid"
)

// Handle user upload:
// 1. Authenticate user
// 2. Parse thumbnail
func (cfg *apiConfig) handlerUploadThumbnail(w http.ResponseWriter, r *http.Request) {
	videoIDString := r.PathValue("videoID")
	videoID, err := uuid.Parse(videoIDString)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ID", err)
		return
	}

	token, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Couldn't find JWT", err)
		return
	}

	userID, err := auth.ValidateJWT(token, cfg.jwtSecret)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Couldn't validate JWT", err)
		return
	}

	fmt.Println("uploading thumbnail for video", videoID, "by user", userID)

	// Implement Upload

	// Set a const maxMemory to 10MB.
	const maxMemory = 10 * 1024 * 1024
	r.ParseMultipartForm(maxMemory)

	// "thumbnail" should match the HTML form input name
	file, header, err := r.FormFile("thumbnail")
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Unable to parse form file", err)
		return
	}
	defer file.Close()

	contentType := header.Header.Get("Content-Type")
	thumbnailDataBytes, err := io.ReadAll(file)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to read content", err)
		return
	}

	video, err := cfg.db.GetVideo(videoID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to get video", err)
		return
	}
	if video.UserID != userID {
		respondWithError(w, http.StatusUnauthorized, "User not video owner", err)
		return
	}

	port := 8091 // XXX: fix with something more permanent
	url := fmt.Sprintf("http://localhost:%d/api/thumbnails/%s", port, videoIDString)
	video.ThumbnailURL = &url
	cfg.db.UpdateVideo(video)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to update video", err)
		return
	}

	videoThumbnails[video.ID] = thumbnail{
		data:      thumbnailDataBytes,
		mediaType: contentType,
	}

	videoDataBytes, err := json.Marshal(video)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to encode video", err)
		return
	}
	fmt.Println(string(videoDataBytes))

	respondWithJSON(w, http.StatusOK, videoDataBytes)
}
