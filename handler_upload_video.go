package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/bootdotdev/learn-file-storage-s3-golang-starter/internal/auth"
	"github.com/google/uuid"
)

type FFProbeOutput struct {
	Streams []FFProbeStream `json:"streams"`
}

type FFProbeStream struct {
	Index         int    `json:"index"`
	CodecType     string `json:"codec_type"`
	Width         int    `json:"width,omitempty"`
	Height        int    `json:"height,omitempty"`
	SampleAspect  string `json:"sample_aspect_ratio,omitempty"`
	DisplayAspect string `json:"display_aspect_ratio,omitempty"`
	AvgFrameRate  string `json:"avg_frame_rate,omitempty"` // e.g. "30/1"
	RFrameRate    string `json:"r_frame_rate,omitempty"`
}

// takes a file path as input and creates and returns a new path to a file with "fast start" encoding.
// It should:
// 1. Create a new string for the output file path. I just appended
// 	  .processing to the input file (which should be the path to the temp file on disk)
// 2. Create a new exec.Cmd using exec.Command
//    The command is ffmpeg and the arguments are -i, the input file path, -c,
//    copy, -movflags, faststart, -f, mp4 and the output file path.

// Better function that returns a clearer filename
func processVideoForFastStart(filePath string) (string, error) {
	outputPath := filePath + ".mp4" // Clear that it's the final MP4

	cmd := exec.Command(
		"ffmpeg",
		"-y",
		"-i", filePath,
		"-c", "copy",
		"-movflags", "faststart",
		"-f", "mp4",
		outputPath,
	)

	log.Println("exec command:", cmd.String())

	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("ffmpeg output: %s", string(out))
		return "", fmt.Errorf("ffmpeg error: %w", err)
	}

	return outputPath, nil
}
func getVideoAspectRatio(filePath string) (string, error) {
	cmd := exec.Command(
		"ffprobe",
		"-v", "error",
		"-print_format", "json",
		"-show_streams",
		filePath,
	)
	log.Println("exec command: ", cmd)

	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("ffmpeg error: %w", err)
	}
	log.Println("getVideoAspectRatio: command output: ", out)

	var ffprobleOut FFProbeOutput
	err = json.Unmarshal(out, &ffprobleOut)
	if err != nil {
		return "", fmt.Errorf("unmarshal error: %w", err)
	}

	ratio := "other" // 16:9, 9:16
	w := float64(ffprobleOut.Streams[0].Width)
	h := float64(ffprobleOut.Streams[0].Height)
	actual := w / h
	ratioHorizontal := 16.0 / 9.0
	ratioVertical := 9.0 / 16.0
	tolerance := 0.03 // ~3%, tweak as needed

	d1 := math.Abs(actual - ratioHorizontal)
	d2 := math.Abs(actual - ratioVertical)

	if d1 <= tolerance {
		return "16:9", nil
	}
	if d2 <= tolerance {
		return "9:16", nil
	}

	return ratio, nil
}

func aspectRatioToKeyPrefix(aspectRatio string) string {
	switch aspectRatio {
	case "16:9":
		return "landscape"
	case "9:16":
		return "portrait"
	default:
		return "other"
	}
}

func (cfg *apiConfig) handlerUploadVideo(w http.ResponseWriter, r *http.Request) {
	// Handle Auth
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
	// Get current videoID
	videoIDString := r.PathValue("videoID")
	videoID, err := uuid.Parse(videoIDString)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ID", err)
		return
	}
	// Get video
	video, err := cfg.db.GetVideo(videoID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to get video", err)
		return
	}
	if video.UserID != userID {
		respondWithError(w, http.StatusUnauthorized, "User not video owner", err)
		return
	}

	log.Println("Upload video", videoID, "by user", userID)

	const maxMemory = 10 << 30 // 1GB
	r.Body = http.MaxBytesReader(w, r.Body, maxMemory)

	// "video" should match the HTML form input name
	videoFile, header, err := r.FormFile("video")
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Unable to parse form videoFile", err)
		return
	}
	defer videoFile.Close()

	// Validate media type.
	mediatype, params, err := mime.ParseMediaType(header.Header.Get("Content-Type"))
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Servers accepts .jpeg or .png files", err)
		return
	}
	log.Println("mediatype: ", mediatype)
	log.Println("params: ", params)
	if !(mediatype == "video/mp4") {
		respondWithError(w, http.StatusBadRequest, "Servers accepts .mp4 files", err)
		return
	}
	// Save uploaded file to temporary file on disk
	tempFile, err := os.CreateTemp("", "tubely-upload.mp4-")
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to write to disk", err)
		return
	}

	defer os.Remove(tempFile.Name())
	defer tempFile.Close()

	numBytesWritten, err := io.Copy(tempFile, videoFile)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to write to disk", err)
		return
	}
	// Get Video Aspect Ratio
	log.Printf("File: %s, Bytes written: %d\n", tempFile.Name(), numBytesWritten)
	aspectRatio, err := getVideoAspectRatio(tempFile.Name())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to get aspect ratio", err)
		return
	}
	log.Println("Video Aspect Ratio: ", aspectRatio)
	log.Println("Video Data: ")
	log.Printf("%+v\n", video)

	processedVideo, err := processVideoForFastStart(tempFile.Name())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to process video for fast start", err)
		return
	}
	defer os.Remove(processedVideo) // Remove the processed file, not a concatenated string
	log.Println("processedVideo: ", processedVideo)

	// Open the PROCESSED file for upload
	processedFile, err := os.Open(processedVideo)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Failed to open processed video", err)
		return
	}
	defer processedFile.Close()

	// random name
	var randomBytes [32]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		respondWithError(w, http.StatusInternalServerError, "Failed to generate filename", err)
		return
	}
	ext := strings.Split(mediatype, "/")[1]
	key := aspectRatioToKeyPrefix(aspectRatio) + "/" + base64.RawURLEncoding.EncodeToString(randomBytes[:]) + "." + ext

	// upload
	putObjOut, err := cfg.s3Client.PutObject(r.Context(), &s3.PutObjectInput{
		Bucket:      &cfg.s3Bucket,
		Key:         &key,
		Body:        processedFile,
		ContentType: &mediatype,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Unable to upload", err)
		return
	}
	// log.Println("putObjOut: ", (putObjOut))

	// save URL
	videoURL := fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", cfg.s3Bucket, cfg.s3Region, key)
	video.VideoURL = &videoURL

	// update video in DB
	err = cfg.db.UpdateVideo(video)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "error on update video", err)
		return
	}
	respondWithJSON(w, http.StatusOK, video)
}
