package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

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

	var byteSlice [32]byte
	rand.Read(byteSlice[:])
	fmt.Println("byteSlice (raw):", byteSlice)
	randomEncodedURL := base64.RawURLEncoding.EncodeToString(byteSlice[:])
	fmt.Println("byteSlice (encoded):", randomEncodedURL)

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

	fmt.Println("Upload thumbnail for video", videoID, "by user", userID)

	// Implement Upload

	// Set a const maxMemory to 10MB.
	// const maxMemory = 10 * 1024 * 1024
	const maxMemory = 10 << 20
	r.ParseMultipartForm(maxMemory)

	// "thumbnail" should match the HTML form input name
	file, header, err := r.FormFile("thumbnail")
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Unable to parse form file", err)
		return
	}
	defer file.Close()

	mediatype, params, err := mime.ParseMediaType(header.Header.Get("Content-Type"))
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Servers accepts .jpeg or .png files", err)
		return
	}
	fmt.Println("mediatype: ", mediatype)
	fmt.Println("params: ", params)
	if !(mediatype == "image/jpeg" || mediatype == "image/png") {
		respondWithError(w, http.StatusBadRequest, "Servers accepts .jpeg or .png files", err)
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

	// Create thumbnail URL.
	port := 8091
	fileExtension := strings.Split(mediatype, "/")[1]
	thumbnailUrl := fmt.Sprintf("http://localhost:%d/assets/%s.%s", port, randomEncodedURL, fileExtension)
	fmt.Printf("Thumbnail URL: %s\n", thumbnailUrl)
	video.ThumbnailURL = &thumbnailUrl
	fileName := fmt.Sprintf("%s.%s", randomEncodedURL, fileExtension)
	thumbnailFilepath := filepath.Join(cfg.assetsRoot, fileName)
	fmt.Printf("Saving thumbnail to: %s\n", thumbnailFilepath)
	// Create thumbnail file
	osFile, err := os.Create(thumbnailFilepath)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "error on create file", err)
		return
	}
	// Write to disk
	numBytesWritten, err := io.Copy(osFile, file)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "error on save to disk", err)
		return
	}
	fmt.Printf("File: %s, Bytes written: %d\n", thumbnailFilepath, numBytesWritten)
	fmt.Println("Video Data: ")
	fmt.Printf("%+v\n", video)
	// Update DB.
	err = cfg.db.UpdateVideo(video)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "error on update video", err)
		return
	}
	respondWithJSON(w, http.StatusOK, video)
}
