package main

import (
	"fmt"
	"hotel-management-backend/internal/config"
	"hotel-management-backend/internal/database"
	db "hotel-management-backend/internal/database"
	"hotel-management-backend/internal/handlers"
	"hotel-management-backend/internal/middleware"
	"hotel-management-backend/internal/utils"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

type Server struct {
	router          *gin.Engine
	dbPool          *pgxpool.Pool
	dbQueries       *database.Queries
	jwt             *utils.JWTManager
	roomHandler     *handlers.RoomHandler
	bookingHandler  *handlers.BookingHandler
	paymentHandler  *handlers.PaymentHandler
	guestHandler    *handlers.GuestHandler
	settingHandler  *handlers.SettingHandler
	activityHandler *handlers.ActivityHandler
}

func init() {
	appEnv := os.Getenv("APP_ENV")
	if appEnv == "" {
		appEnv = "development"
		_ = os.Setenv("APP_ENV", appEnv)
	}

	envFile := fmt.Sprintf(".env.%s", appEnv)
	if err := godotenv.Load(envFile); err != nil {
		log.Printf("Warning: %s not found", envFile)
	}

	log.Printf("Running in %s mode", appEnv)
}

func main() {
	if os.Getenv("APP_ENV") == "production" {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}

	cfg := config.Load()
	jwtManager, err := utils.NewJWTManager(
		cfg.AccessTokenSecret,
		cfg.RefreshTokenSecret,
		15*time.Minute,
		7*24*time.Hour,
	)
	if err != nil {
		log.Fatalf("JWT initialization failed: %v", err)
	}

	pool, err := db.Connect(cfg)
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}
	defer pool.Close()

	r := gin.New()
	r.Use(
		cors.New(cors.Config{
			AllowOrigins: []string{
				"http://localhost:3000"},
			AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization"},
			ExposeHeaders:    []string{"Content-Length"},
			AllowCredentials: true,
			MaxAge:           12 * time.Hour,
		}),
		gin.Logger(),
		gin.Recovery(),
	)

	queries := database.New(pool)

	server := &Server{
		router:          r,
		dbPool:          pool,
		dbQueries:       queries,
		jwt:             jwtManager,
		roomHandler:     handlers.NewRoomHandler(queries),
		bookingHandler:  handlers.NewBookingHandler(queries, pool),
		paymentHandler:  handlers.NewPaymentHandler(queries, pool),
		guestHandler:    handlers.NewGuestHandler(queries),
		settingHandler:  handlers.NewSettingHandler(queries),
		activityHandler: handlers.NewActivityHandler(queries),
	}

	server.setupRoutes()
	for _, route := range r.Routes() {
		log.Printf("[REGISTERED] %s %s",
			route.Method,
			route.Path,
		)
	}
	port := cfg.Port
	if port == "" {
		port = "8080"
	}

	log.Printf("Server running on port %s...\n", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

func (s *Server) setupRoutes() {
	userHandler := &handlers.UserHandler{
		DB:         s.dbQueries,
		JWTManager: s.jwt,
	}

	s.router.GET("", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"message": "Welcome to Demo Riverside Hotel API",
		})
	})
	s.router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "healthy",
			"message": "Server is running",
		})
	})

	auth := s.router.Group("/auth")
	{
		auth.POST("/register", userHandler.Register)
		auth.POST("/login", userHandler.LogIn)
		auth.POST("/refresh", userHandler.Refresh)
		auth.POST("/logout", userHandler.LogOut)
	}

	users := s.router.Group("/user")
	{
		users.GET("/me", middleware.AuthMiddleware(s.jwt, s.dbQueries), userHandler.GetUser)
		users.POST("/avatar", middleware.AuthMiddleware(s.jwt, s.dbQueries), userHandler.CreateAvatar)
		users.DELETE("/avatar", middleware.AuthMiddleware(s.jwt, s.dbQueries), userHandler.DeleteAvatar)
	}

	otp := s.router.Group("/otp", middleware.AuthMiddleware(s.jwt, s.dbQueries))
	{
		otp.POST("/send", userHandler.SendOTP)
		otp.POST("/verify", userHandler.VerifyOTP)
	}

	admin := s.router.Group(
		"/admin",
		middleware.AuthMiddleware(s.jwt, s.dbQueries),
		middleware.RequireRole("admin"),
	)
	{
		admin.GET("/users", userHandler.ListUsers)
		admin.POST("/users/:id/ban", userHandler.BanUser)
		admin.POST("/users/:id/unban", userHandler.UnbanUser)
		admin.PATCH("/users/:id/role", userHandler.ChangeUserRole)
		admin.POST("/users/:id/logout", userHandler.ForceLogoutUser)
		admin.DELETE("/users/:id", userHandler.DeleteUser)
	}

	api := s.router.Group("")

	// Public room & settings read routes
	api.GET("/rooms", s.roomHandler.GetRooms)
	api.GET("/rooms/available", s.roomHandler.GetAvailableRooms)
	api.GET("/settings", s.settingHandler.GetSettings)

	// api.POST("/bookings/lookup", middleware.RateLimiter(), s.bookingHandler.LookupGuestBookings)
	api.POST("/bookings/lookup", s.bookingHandler.LookupGuestBookings)

	// Protected routes
	protected := api.Group("")
	protected.Use(middleware.AuthMiddleware(s.jwt, s.dbQueries))
	{
		protected.POST("/bookings", middleware.RequireVerified(s.dbQueries), s.bookingHandler.CreateBooking)
		protected.GET("/bookings", s.bookingHandler.GetBookings)
		protected.PATCH("/bookings/:id/status", s.bookingHandler.SetBookingStatus)

		staff := protected.Group("")
		staff.Use(middleware.RequireRole("staff", "admin"))
		{
			staff.POST("/rooms", s.roomHandler.CreateRoom)
			staff.PUT("/rooms/:id", s.roomHandler.UpdateRoom)
			staff.DELETE("/rooms/:id", s.roomHandler.DeleteRoom)
			staff.POST("/bookings/:id/check-out", s.bookingHandler.CheckOut)
			staff.POST("/bookings/:id/payments", s.paymentHandler.AddPayment)
			staff.GET("/payments", s.paymentHandler.GetPayments)
			staff.GET("/guests", s.guestHandler.GetGuests)
			staff.POST("/guests", s.guestHandler.CreateGuest)
			staff.PUT("/guests/:id", s.guestHandler.UpdateGuest)
			staff.PUT("/settings", s.settingHandler.UpdateSettings)
			staff.GET("/activities", s.activityHandler.GetActivities)
		}
	}
}
