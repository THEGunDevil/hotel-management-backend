package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
	"io"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/cloudinary/cloudinary-go/v2"
	"github.com/cloudinary/cloudinary-go/v2/api/uploader"
	"github.com/gin-gonic/gin"
)

const maxRoomImageBytes = 5 * 1024 * 1024

var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

func roomCloudinary() (*cloudinary.Cloudinary, error) {
	cloud := os.Getenv("CLOUDINARY_CLOUD_NAME")
	key := os.Getenv("CLOUDINARY_API_KEY")
	secret := os.Getenv("CLOUDINARY_API_SECRET")
	if cloud == "" || key == "" || secret == "" {
		return nil, errors.New("image storage is not configured")
	}
	return cloudinary.NewFromParams(cloud, key, secret)
}

// destroyRoomImage removes one stored image. It never fails the request.
func destroyRoomImage(publicID string) {
	if strings.TrimSpace(publicID) == "" {
		return
	}
	cld, err := roomCloudinary()
	if err != nil {
		log.Printf("[Room Image] skip delete %q: %v", publicID, err)
		return
	}
	_, err = cld.Upload.Destroy(ctxBackground(), uploader.DestroyParams{
		PublicID:     publicID,
		ResourceType: "image",
		Type:         "upload",
	})
	if err != nil {
		log.Printf("[Room Image] could not delete %q from storage: %v", publicID, err)
	}
}

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", os.Getpid())
	}
	return hex.EncodeToString(b)
}

// POST /rooms/:id/image (admin). Uploads the new image first, saves it to the
// room, and only then deletes the old image.
func (h *RoomHandler) UploadRoomImage(c *gin.Context) {
	roomID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	room, err := h.DB.GetRoomByID(ctx, roomID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Room not found"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRoomImageBytes+1024*1024)
	fileHeader, err := c.FormFile("image")
	if err != nil {
		badRequest(c, "Choose an image file.")
		return
	}
	if fileHeader.Size > maxRoomImageBytes {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Image is larger than 5 MB."})
		return
	}
	if fileHeader.Size <= 0 {
		badRequest(c, "The image file is empty.")
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Could not read the image file."})
		return
	}
	defer file.Close()

	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		badRequest(c, "Could not read the image file.")
		return
	}
	contentType := http.DetectContentType(head[:n])
	if _, ok := allowedImageTypes[contentType]; !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Only JPEG, PNG or WebP images are allowed."})
		return
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Could not read the image file."})
		return
	}

	cld, err := roomCloudinary()
	if err != nil {
		log.Printf("[Room Image] upload unavailable: %v", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Image storage is not configured."})
		return
	}
	publicID := fmt.Sprintf("room_%s_%s", uuidString(room.ID), randomToken(6))
	resp, err := cld.Upload.Upload(ctx, file, uploader.UploadParams{
		PublicID: publicID,
		Folder:   "rooms",
	})
	if err != nil {
		log.Printf("[Room Image] upload failed for room %s: %v", room.Number, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "Could not upload the image. Try again."})
		return
	}

	updated, err := h.DB.SetRoomImage(ctx, database.SetRoomImageParams{
		ID:            room.ID,
		Image:         resp.SecureURL,
		ImagePublicID: resp.PublicID,
	})
	if err != nil {
		log.Printf("[Room Image] save failed for room %s: %v", room.Number, err)
		destroyRoomImage(resp.PublicID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not save the image."})
		return
	}

	// Only now the old image is removed. Failure here is best-effort.
	if room.ImagePublicID != "" && room.ImagePublicID != resp.PublicID {
		destroyRoomImage(room.ImagePublicID)
	}

	logAudit(c, h.DB, "room.image", "room", uuidString(room.ID),
		fmt.Sprintf("Changed image for room %s", room.Number), nil)
	c.JSON(http.StatusOK, updated)
}

// DELETE /rooms/:id/image (admin)
func (h *RoomHandler) DeleteRoomImage(c *gin.Context) {
	roomID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	room, err := h.DB.GetRoomByID(ctx, roomID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Room not found"})
		return
	}
	updated, err := h.DB.ClearRoomImage(ctx, roomID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not remove the image."})
		return
	}
	if room.ImagePublicID != "" {
		destroyRoomImage(room.ImagePublicID)
	}
	logAudit(c, h.DB, "room.image_delete", "room", uuidString(room.ID),
		fmt.Sprintf("Removed image for room %s", room.Number), nil)
	c.JSON(http.StatusOK, updated)
}
