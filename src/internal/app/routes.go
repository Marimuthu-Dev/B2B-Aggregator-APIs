package app

import (
	"time"

	"b2b-diagnostic-aggregator/apis/internal/handlers"
	"b2b-diagnostic-aggregator/apis/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerMiddleware(r *gin.Engine, dbReady bool) {
	r.Use(middleware.CORSMiddleware(middleware.DefaultCORSConfig()))
	r.Use(middleware.RecoveryMiddleware())
	r.Use(middleware.ContextMiddleware())
	r.Use(middleware.LoggingMiddleware())
	r.Use(middleware.ValidationErrorMiddleware())
	if !dbReady {
		r.Use(func(c *gin.Context) {
			if c.Request.URL.Path == "/ping" {
				c.Next()
				return
			}
			c.JSON(503, gin.H{
				"Success":   false,
				"Message":   "Database unavailable",
				"Timestamp": time.Now().UTC().Format(time.RFC3339),
			})
			c.Abort()
		})
	}
}

func registerRoutes(r *gin.Engine, jwtSecret string, deps routeDeps) {
	registerPublicRoutes(r, deps)
	registerProtectedRoutes(r, jwtSecret, deps)
}

type routeDeps struct {
	packageHandler        *handlers.PackageHandler
	loginHandler          *handlers.LoginHandler
	clientHandler         *handlers.ClientHandler
	clientLocationHandler *handlers.ClientLocationHandler
	employeeHandler       *handlers.EmployeeHandler
	labHandler            *handlers.LabHandler
	storeHandler          *handlers.StoreHandler
	leadHandler           *handlers.LeadHandler
	testHandler           *handlers.TestHandler
	employmentTypeHandler *handlers.EmploymentTypeHandler
	dashboardHandler           *handlers.DashboardHandler
	locationHandler            *handlers.LocationHandler
	notificationMonitorHandler *handlers.NotificationMonitorHandler
}

func registerPublicRoutes(r *gin.Engine, deps routeDeps) {
	v1 := r.Group("/api/v1")
	login := v1.Group("/login")
	{
		login.POST("", deps.loginHandler.Login)
		login.POST("/forgot-password", deps.loginHandler.ForgotPasswordReset)
		login.POST("/forgot-password-key", deps.loginHandler.CreateForgotPasswordKey)
		login.GET("/forgot-password-key/validate", deps.loginHandler.ValidateForgotPasswordKey)
		login.GET("/forgot-password-key", deps.loginHandler.GetForgotPasswordKey)
		login.POST("/change-password", deps.loginHandler.ChangePassword)
		login.GET("/profile", deps.loginHandler.GetProfile) // public with X-Domain + userId or mobileNumber
	}
	public := v1.Group("/public")
	{
		public.GET("/leads/reports/download/:encrypted_id", deps.leadHandler.GetReportDownloadURLPublic)
	}
	if deps.locationHandler != nil {
		registerLocationRoutes(v1, deps.locationHandler)
	}
	r.GET("/ping", handlers.Ping)
}

func registerProtectedRoutes(r *gin.Engine, jwtSecret string, deps routeDeps) {
	v1 := r.Group("/api/v1")
	api := v1.Group("")
	api.Use(middleware.AuthMiddleware(jwtSecret))
	{
		registerPackageRoutes(api, deps.packageHandler)
		registerClientRoutes(api, deps.clientHandler)
		registerClientLocationRoutes(api, deps.clientLocationHandler)
		registerEmployeeRoutes(api, deps.employeeHandler)
		registerLabRoutes(api, deps.labHandler)
		registerStoreRoutes(api, deps.storeHandler)
		registerLeadRoutes(api, deps.leadHandler, deps.employmentTypeHandler)
		registerTestRoutes(api, deps.testHandler)
		registerEmploymentTypeRoutes(api, deps.employmentTypeHandler)
		registerDashboardRoutes(api, deps.dashboardHandler)
		registerNotificationRoutes(api, deps.notificationMonitorHandler)
	}
}

func registerLocationRoutes(rg *gin.RouterGroup, handler *handlers.LocationHandler) {
	rg.GET("/locations/states", handler.GetStates)
	rg.GET("/locations/cities", handler.GetCities)
	rg.GET("/locations/cities/:state_id", handler.GetCitiesByStateID)
	// Also register root /states and /cities under /api/v1 for convenience
	rg.GET("/states", handler.GetStates)
	rg.GET("/cities", handler.GetCities)
	rg.GET("/cities/:state_id", handler.GetCitiesByStateID)
}

func registerPackageRoutes(api *gin.RouterGroup, handler *handlers.PackageHandler) {
	packages := api.Group("/packages")
	{
		packages.GET("", handler.GetAll)
		packages.GET("/", handler.GetAll)
		packages.GET("/with-tests-details", handler.GetAllWithTestsDetails)
		packages.GET("/:id", handler.GetByID)
		packages.POST("", handler.Create)
		packages.POST("/", handler.Create)
		packages.POST("/with-tests", handler.CreateWithTests)
		packages.PUT("/:id", handler.UpdatePackageStatus)
		packages.DELETE("/:id", handler.Delete)
		packages.POST("/client-mapping", handler.CreatePackageClientMapping)
		packages.GET("/client-mapping", handler.GetAllPackageClientMappings)
		packages.PUT("/client-mapping/:id", handler.UpdatePackageClientMappingStatus)
		packages.POST("/lab-mapping", handler.CreatePackageLabMapping)
		packages.GET("/lab-mapping", handler.GetAllPackageLabMappings)
		packages.PUT("/lab-mapping/:id", handler.UpdatePackageLabMappingStatus)
	}
}

func registerClientRoutes(api *gin.RouterGroup, handler *handlers.ClientHandler) {
	clients := api.Group("/clients")
	{
		clients.GET("", handler.GetAll)
		clients.GET("/", handler.GetAll)
		clients.GET("/:id/mou/download-url", handler.GetMoUDownloadURL)
		clients.GET("/:id/brand-mappings", handler.GetBrandMappings)
		clients.GET("/:id", handler.GetByID)
		clients.GET("/contact", handler.GetByContactNumber)
		clients.POST("", handler.Create)
		clients.POST("/", handler.Create)
		clients.PUT("/:id", handler.Update)
		clients.DELETE("/:id", handler.Delete)
	}
}

func registerClientLocationRoutes(api *gin.RouterGroup, handler *handlers.ClientLocationHandler) {
	loc := api.Group("/client/:client_id/locations")
	{
		loc.GET("", handler.GetAllByClientID)
		loc.GET("/", handler.GetAllByClientID)
		loc.GET("/:id", handler.GetByID)
		loc.POST("", handler.Create)
		loc.POST("/", handler.Create)
		loc.PUT("/:id", handler.Update)
		loc.DELETE("/:id", handler.Delete)
	}
}

func registerEmployeeRoutes(api *gin.RouterGroup, handler *handlers.EmployeeHandler) {
	employees := api.Group("/employees")
	{
		employees.GET("", handler.GetAll)
		employees.GET("/", handler.GetAll)
		employees.GET("/search", handler.GetByContactNumber)
		employees.GET("/:id", handler.GetByID)
		employees.POST("", handler.Create)
		employees.POST("/", handler.Create)
		employees.PUT("/:id", handler.Update)
		employees.DELETE("/:id", handler.Delete)
	}
}

func registerLabRoutes(api *gin.RouterGroup, handler *handlers.LabHandler) {
	labs := api.Group("/labs")
	{
		labs.GET("", handler.GetAll)
		labs.GET("/", handler.GetAll)
		labs.GET("/contact", handler.GetByContactNumber)
		labs.GET("/:id/mou/download-url", handler.GetLabMoUDownloadURL)
		labs.GET("/:id", handler.GetByID)
		labs.POST("", handler.Create)
		labs.POST("/", handler.Create)
		labs.PUT("/:id", handler.Update)
		labs.DELETE("/:id", handler.Delete)
	}
}

func registerStoreRoutes(api *gin.RouterGroup, handler *handlers.StoreHandler) {
	stores := api.Group("/stores")
	{
		stores.GET("", handler.GetAll)
		stores.GET("/", handler.GetAll)
		stores.GET("/:id", handler.GetByID)
		stores.POST("", handler.Create)
		stores.POST("/", handler.Create)
		stores.PUT("/:id", handler.Update)
	}
}

func registerLeadRoutes(api *gin.RouterGroup, handler *handlers.LeadHandler, etHandler *handlers.EmploymentTypeHandler) {
	leads := api.Group("/leads")
	{
		leads.GET("", handler.GetAll)
		leads.GET("/", handler.GetAll)
		if etHandler != nil {
			leads.GET("/employment-types", etHandler.GetActive)
		}
		leads.GET("/:id", handler.GetByID)
		leads.POST("", handler.Create)
		leads.POST("/", handler.Create)
		leads.PUT("/:id", handler.Update)
		leads.DELETE("/:id", handler.Delete)
		leads.POST("/bulk-status", handler.BulkUpdateStatus)
		leads.POST("/bulk-upload", handler.BulkImportCsv)
		leads.POST("/:id/reports/upload", handler.UploadReport)
		leads.POST("/:id/reports/approve", handler.ApproveReport)
		leads.GET("/:id/reports/download-url", handler.GetReportDownloadURL)
	}
}

func registerDashboardRoutes(api *gin.RouterGroup, handler *handlers.DashboardHandler) {
	if handler == nil {
		return
	}
	dashboard := api.Group("/dashboard")
	{
		dashboard.GET("/lab-tracking", handler.GetLabTracking)
		dashboard.GET("/lab-tracking/filters", handler.GetLabTrackingFilters)
		dashboard.GET("/candidate-summary", handler.GetCandidateSummary)
		dashboard.GET("/candidate-summary/filters", handler.GetCandidateSummaryFilters)
	}
}

func registerNotificationRoutes(api *gin.RouterGroup, handler *handlers.NotificationMonitorHandler) {
	if handler == nil {
		return
	}
	notifications := api.Group("/dashboard/notifications")
	{
		notifications.GET("/summary", handler.GetSummary)
		notifications.GET("/:channel/backlog", handler.GetBacklog)
		notifications.GET("/:channel/history/daily", handler.GetDailyHistory)
		notifications.GET("/:channel/history/hourly", handler.GetHourlyHistory)
		notifications.GET("/:channel/messages", handler.GetMessages)
	}
}

func registerEmploymentTypeRoutes(api *gin.RouterGroup, handler *handlers.EmploymentTypeHandler) {
	types := api.Group("/employment-types")
	{
		types.GET("", handler.GetActive)
		types.GET("/", handler.GetActive)
	}
}

func registerTestRoutes(api *gin.RouterGroup, handler *handlers.TestHandler) {
	tests := api.Group("/tests")
	{
		tests.GET("", handler.GetAll)
		tests.GET("/", handler.GetAll)
		tests.GET("/active", handler.GetActive)
		tests.GET("/:id", handler.GetByID)
	}
}
