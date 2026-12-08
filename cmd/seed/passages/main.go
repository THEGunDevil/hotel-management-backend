package main

import (
	"context"
	"log"
	"os"
	"strings"
	"typerush/internal/database"
	"typerush/internal/utils/parser"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	ctx := context.Background()
	PD_DATABASE_URL := "postgresql://typetype_db_user:IFFYLCWserdn4xU8cdOxEJ0jvY6Lc1yG@dpg-dc4qs197lnhs739hadn0-a.singapore-postgres.render.com/typetype_db"
	// LOCAL_DATABASE_URL := "postgresql://postgres:1411621570@localhost:5432/typerush"
	// Database connection
	// pool, err := pgxpool.New(ctx, LOCAL_DATABASE_URL)
	pool, err := pgxpool.New(ctx, PD_DATABASE_URL)
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}
	defer pool.Close()

	// Initialize SQLC Queries
	db := database.New(pool)

	// Read file
	content, err := os.ReadFile(
		"C:/Users/pc/Codes/typetype-frontend/public/book.txt",
	)
	if err != nil {
		log.Fatal("Failed to read file:", err)
	}
	preferredPassageLen := 200

	var wordArray []string
	wordArray = strings.Split(parser.CleanPassage(string(content)), " ")
	for i := 0; i < len(wordArray); i += preferredPassageLen {
		end := i + preferredPassageLen

		if end > len(wordArray) {
			end = len(wordArray)
		}

		newPassage := strings.Join(wordArray[i:end], " ")

		_, err = db.CreatePassage(ctx, database.CreatePassageParams{
			Content:  newPassage,
			Language: "en",
		})
		if err != nil {
			log.Fatal("Failed to create passage:", err)
		}

	}
	log.Println("Passage imported successfully!")
}
