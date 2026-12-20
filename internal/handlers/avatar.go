package handlers

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"hotel-management-backend/internal/database"

	"github.com/cloudinary/cloudinary-go/v2"
	"github.com/cloudinary/cloudinary-go/v2/api/uploader"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

type avatar_url string

func (h *UserHandler) CreateAvatar(c *gin.Context) {
	userIDStr := c.GetString("userID")
	if userIDStr == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var userID pgtype.UUID
	if err := userID.Scan(userIDStr); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid user id"})
		return
	}
	cloudinaryURL := fmt.Sprintf(
		"cloudinary://%s:%s@%s",
		os.Getenv("CLOUDINARY_API_KEY"),
		os.Getenv("CLOUDINARY_API_SECRET"),
		os.Getenv("CLOUDINARY_CLOUD_NAME"),
	)
	// 1. Bind and Validate JSON payload
	fileHeader, err := c.FormFile("avatar")
	if err != nil {
		log.Printf("[Avatar File Failed] Input validation error: %v | Client IP: %s", err, c.ClientIP())
		c.JSON(http.StatusBadRequest, gin.H{"error": "Could not process the avatar file."})
		return
	}

	avatar, err := fileHeader.Open()
	if err != nil {
		log.Printf("[Avatar File Failed] Could not open uploaded file: %v | Client IP: %s", err, c.ClientIP())
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process file"})
		return
	}
	defer avatar.Close()

	// 2. Upload to Cloudinary
	cld, err := cloudinary.NewFromURL(cloudinaryURL)
	if err != nil {
		log.Printf("[Cloudinary Connection Failed] there was an error whiling connecting to Cloudinary :%v", err)
		return
	}
	publicID := fmt.Sprintf("avatars/user_%s", userID.String()[:8])
	resp, err := cld.Upload.Upload(c, avatar, uploader.UploadParams{
		PublicID: publicID,
		Folder:   "avatars",
	})
	if err != nil {
		log.Printf("[Avatar File Upload Failed] there was an err while uploading the file: %v", err)
		c.JSON(http.StatusConflict, gin.H{"error": "Could not upload the avatar."})
		return
	}
	// 3. Save to Database (Mocking database logic here)
	err = h.DB.UpdateAvatar(c, database.UpdateAvatarParams{
		ID:        userID,
		AvatarUrl: pgtype.Text{String: resp.SecureURL, Valid: true},
	})
	if err != nil {
		log.Printf("[Avatar Update Failed] failed updating user avatar: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed your user profile picture"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"message": "avatar added successfully!",
	})
}
func (h *UserHandler) DeleteAvatar(c *gin.Context) {
	userIDStr := c.GetString("userID")
	if userIDStr == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var userID pgtype.UUID
	if err := userID.Scan(userIDStr); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid user id"})
		return
	}
	cloudinaryURL := fmt.Sprintf(
		"cloudinary://%s:%s@%s",
		os.Getenv("CLOUDINARY_API_KEY"),
		os.Getenv("CLOUDINARY_API_SECRET"),
		os.Getenv("CLOUDINARY_CLOUD_NAME"),
	)
	// 2. Upload to Cloudinary
	cld, err := cloudinary.NewFromURL(cloudinaryURL)
	if err != nil {
		log.Printf("[Cloudinary Connection Failed] there was an error whiling connecting to Cloudinary :%v", err)
		return
	}
	publicID := fmt.Sprintf("avatars/user_%s", userID.String()[:8])
	_, err = cld.Upload.Destroy(c, uploader.DestroyParams{
		PublicID: publicID,
		Type: "upload",
		ResourceType: "image",
	})
	log.Println(err)
	if err != nil {
		log.Printf("[Avatar File deletion Failed] there was an err while deleting the file: %v", err)
		c.JSON(http.StatusConflict, gin.H{"error": "Could not upload the avatar."})
		return
	}
	// 3. Save to Database (Mocking database logic here)
	err = h.DB.UpdateAvatar(c, database.UpdateAvatarParams{
		ID:        userID,
		AvatarUrl: pgtype.Text{Valid: false},
	})
	if err != nil {
		log.Printf("[Avatar Update Failed] failed updating user avatar: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed your user profile picture"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"message": "avatar added successfully!",
	})
}