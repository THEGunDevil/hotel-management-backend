package main

import (
	"context"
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
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

type Server struct {
	limits            *middleware.RateLimits
	router            *gin.Engine
	dbPool            *pgxpool.Pool
	dbQueries         *database.Queries
	jwt               *utils.JWTManager
	roomHandler       *handlers.RoomHandler
	bookingHandler    *handlers.BookingHandler
	paymentHandler    *handlers.PaymentHandler
	guestHandler      *handlers.GuestHandler
	settingHandler    *handlers.SettingHandler
	activityHandler   *handlers.ActivityHandler
	controlHandler    *handlers.ControlHandler
	nightAuditHandler *handlers.NightAuditHandler
	hotelName         string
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

	limits, err := middleware.NewRateLimits()
	if err != nil {
		log.Fatalf("Rate limit initialization failed: %v", err)
	}
	defer limits.Close()

	r := gin.New()
	r.Use(
		cors.New(cors.Config{
			AllowOrigins: []string{
				"http://localhost:3000", "https://hotel-management-frontend-tawny.vercel.app"},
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

	// Trust proxies only when explicitly configured. By default no proxy is
	// trusted, so spoofed X-Forwarded-For headers cannot bypass rate limits.
	trusted := []string{}
	if v := os.Getenv("TRUSTED_PROXIES"); v != "" {
		for _, p := range strings.Split(v, ",") {
			if t := strings.TrimSpace(p); t != "" {
				trusted = append(trusted, t)
			}
		}
	}
	if err := r.SetTrustedProxies(trusted); err != nil {
		log.Fatalf("SetTrustedProxies failed: %v", err)
	}

	server := &Server{
		router:            r,
		dbPool:            pool,
		dbQueries:         queries,
		jwt:               jwtManager,
		roomHandler:       handlers.NewRoomHandler(queries),
		bookingHandler:    handlers.NewBookingHandler(queries, pool),
		paymentHandler:    handlers.NewPaymentHandler(queries, pool),
		guestHandler:      handlers.NewGuestHandler(queries),
		settingHandler:    handlers.NewSettingHandler(queries),
		activityHandler:   handlers.NewActivityHandler(queries),
		controlHandler:    handlers.NewControlHandler(queries),
		nightAuditHandler: handlers.NewNightAuditHandler(queries, pool),
		hotelName:         cfg.HotelName,
		limits:            limits,
	}

	server.setupRoutes()

	// Cancel expired unconfirmed guest requests (15 min in SMS mode, 24 h when off).
	// Unverified accounts are kept so the guest can verify later.
	cleanup := func() {
		server.bookingHandler.CancelExpiredGuestBookings(context.Background())
	}
	go func() {
		cleanup()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			cleanup()
		}
	}()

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
			"message": fmt.Sprintf("Welcome to %s API", s.hotelName),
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
		auth.POST("/register", s.limits.RateLimiterWith(10, time.Minute), userHandler.Register)
		auth.POST("/login", s.limits.RateLimiterWith(20, time.Minute), s.limits.LoginAccountLimit(), userHandler.LogIn)
		auth.POST("/refresh", userHandler.Refresh)
		auth.POST("/logout", userHandler.LogOut)
	}

	users := s.router.Group("/user")
	{
		users.GET("/me", middleware.AuthMiddleware(s.jwt, s.dbQueries), userHandler.GetUser)
		users.POST("/avatar", middleware.AuthMiddleware(s.jwt, s.dbQueries), userHandler.CreateAvatar)
		users.DELETE("/avatar", middleware.AuthMiddleware(s.jwt, s.dbQueries), userHandler.DeleteAvatar)
	}

	otp := s.router.Group("/otp", middleware.AuthMiddleware(s.jwt, s.dbQueries), s.limits.RateLimiterWith(10, time.Minute))
	{
		otp.POST("/send", userHandler.SendOTP)
		otp.POST("/verify", userHandler.VerifyOTP)
	}

	authed := middleware.AuthMiddleware(s.jwt, s.dbQueries)

	// Staff and admin can read the user list. Staff see it read-only.
	adminRead := s.router.Group("/admin", authed, middleware.RequireRole("staff", "admin"))
	{
		adminRead.GET("/users", userHandler.ListUsers)
		adminRead.GET("/users/export", userHandler.ExportUsers)
		adminRead.GET("/users/lookup", userHandler.LookupUsers)
		adminRead.GET("/users/:id", userHandler.GetUserDetail)
		adminRead.GET("/dashboard", s.controlHandler.GetDashboard)
		adminRead.GET("/calendar", s.controlHandler.GetCalendar)
		adminRead.GET("/search", s.limits.RateLimiterWith(60, time.Minute), s.controlHandler.GlobalSearch)
		adminRead.GET("/guests-crm", s.controlHandler.ListGuestCRM)
		adminRead.GET("/guests-crm/export", s.controlHandler.ExportGuestCRM)
		adminRead.GET("/guests-crm/:phone", s.controlHandler.GetGuestCRM)
	}

	// Admin-only routes. Every change here is written to the audit log.
	admin := s.router.Group("/admin", authed, middleware.RequireRole("admin"))
	{
		admin.POST("/users/:id/ban", userHandler.BanUser)
		admin.POST("/users/:id/unban", userHandler.UnbanUser)
		admin.PATCH("/users/:id/role", userHandler.ChangeUserRole)
		admin.POST("/users/:id/logout", userHandler.ForceLogoutUser)
		admin.POST("/users/:id/verify-email", userHandler.ForceVerifyEmail)
		admin.POST("/users/:id/verify-phone", userHandler.ForceVerifyPhone)
		admin.PUT("/users/:id/notes", userHandler.UpdateUserNotes)
		admin.DELETE("/users/:id", userHandler.DeleteUser)
		admin.POST("/staff", userHandler.CreateStaffUser)
		admin.GET("/audit-logs", s.controlHandler.ListAuditLogs)
		admin.GET("/audit-logs/export", s.controlHandler.ExportAuditLogs)
		admin.POST("/night-audit", s.nightAuditHandler.RunNightAudit)
		admin.GET("/night-audit", s.nightAuditHandler.GetNightAudit)
		admin.GET("/night-audit/history", s.nightAuditHandler.ListNightAudits)
		admin.GET("/settings", s.settingHandler.GetSettings)
		admin.PUT("/settings", s.settingHandler.UpdateSettings)
		admin.PUT("/guests-crm/:phone", s.controlHandler.UpdateGuestCRM)
	}

	api := s.router.Group("")

	// Public room & settings read routes
	api.GET("/rooms", s.roomHandler.GetRooms)
	api.GET("/rooms/available", s.roomHandler.GetAvailableRooms)
	api.GET("/settings/public", s.limits.RateLimiterWith(120, time.Minute), s.settingHandler.GetPublicSettings)

	// Public booking routes (guests can request a booking without an account)
	api.POST("/bookings/lookup", s.limits.RateLimiterWith(20, time.Minute), s.bookingHandler.LookupGuestBookings)
	api.POST("/bookings",
		s.limits.RateLimiterWith(10, time.Minute),
		middleware.OptionalAuthMiddleware(s.jwt, s.dbQueries),
		s.bookingHandler.CreateBooking,
	)
	api.POST("/bookings/:id/resend-otp", s.limits.RateLimiterWith(10, time.Minute), s.bookingHandler.ResendBookingOTP)
	api.POST("/bookings/:id/verify-otp", s.limits.RateLimiterWith(10, time.Minute), s.bookingHandler.VerifyBookingOTP)

	// Protected routes
	protected := api.Group("")
	protected.Use(middleware.AuthMiddleware(s.jwt, s.dbQueries))
	{
		protected.GET("/bookings", s.bookingHandler.GetBookings)
		protected.PATCH("/bookings/:id/status", s.bookingHandler.SetBookingStatus)
		protected.POST("/bookings/:id/cancel", s.bookingHandler.CancelBooking)

		staff := protected.Group("")
		staff.Use(middleware.RequireRole("staff", "admin"))
		{
			staff.PATCH("/rooms/:id/status", s.roomHandler.UpdateRoomStatus)
			staff.POST("/bookings/:id/confirm", s.bookingHandler.ConfirmBooking)
			staff.POST("/bookings/:id/check-in", s.bookingHandler.CheckInBooking)
			staff.POST("/bookings/:id/check-out", s.bookingHandler.CheckOut)
			staff.POST("/bookings/walk-in", s.bookingHandler.WalkInCheckIn)
			staff.POST("/bookings/manual", s.bookingHandler.CreateStaffBooking)
			staff.POST("/bookings/:id/payments", s.paymentHandler.AddPayment)
			staff.GET("/payments", s.paymentHandler.GetPayments)
			staff.GET("/guests", s.guestHandler.GetGuests)
			staff.GET("/activities", s.activityHandler.GetActivities)
		}

		adminOnly := protected.Group("")
		adminOnly.Use(middleware.RequireRole("admin"))
		{
			adminOnly.POST("/rooms", s.roomHandler.CreateRoom)
			adminOnly.PUT("/rooms/:id", s.roomHandler.UpdateRoom)
			adminOnly.DELETE("/rooms/:id", s.roomHandler.DeleteRoom)
			adminOnly.POST("/rooms/:id/image", s.limits.RateLimiterWith(20, time.Minute), s.roomHandler.UploadRoomImage)
			adminOnly.DELETE("/rooms/:id/image", s.limits.RateLimiterWith(20, time.Minute), s.roomHandler.DeleteRoomImage)
			adminOnly.POST("/guests", s.guestHandler.CreateGuest)
			adminOnly.PUT("/guests/:id", s.guestHandler.UpdateGuest)
			adminOnly.POST("/payments/:id/verify", s.paymentHandler.VerifyPayment)
			adminOnly.POST("/payments/:id/reject", s.paymentHandler.RejectPayment)
		}
	}
}
