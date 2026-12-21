package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

/*
NotificationsHandler manages user notifications for background operations like tailoring and scraping.
*/
type NotificationsHandler struct {
	DB *pgxpool.Pool
}

/*
NotificationItem represents a single notification record.
*/
type NotificationItem struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	JobID     *string   `json:"job_id,omitempty"`
	Title     string    `json:"title"`
	Message   string    `json:"message"`
	Reasoning *string   `json:"reasoning,omitempty"`
	IsRead    bool      `json:"is_read"`
	CreatedAt time.Time `json:"created_at"`
}

/*
NewNotificationsHandler initializes a new NotificationsHandler.
*/
func NewNotificationsHandler(dbPool *pgxpool.Pool) *NotificationsHandler {
	return &NotificationsHandler{
		DB: dbPool,
	}
}

/*
GetNotifications returns the most recent notifications for the authenticated user.
*/
func (handler *NotificationsHandler) GetNotifications(ginContext *gin.Context) {
	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)

	if handler.DB == nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Database unavailable"})
		return
	}

	rows, queryError := handler.DB.Query(
		ginContext.Request.Context(),
		`SELECT id, user_id, title, message, is_read, created_at, job_id, reasoning
		 FROM notifications
		 WHERE user_id = $1
		 ORDER BY created_at DESC
		 LIMIT 50`,
		userID,
	)
	if queryError != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Failed fetching notifications: " + queryError.Error()})
		return
	}
	defer rows.Close()

	notificationsList := make([]NotificationItem, 0)
	for rows.Next() {
		var item NotificationItem
		if scanError := rows.Scan(&item.ID, &item.UserID, &item.Title, &item.Message, &item.IsRead, &item.CreatedAt, &item.JobID, &item.Reasoning); scanError == nil {
			notificationsList = append(notificationsList, item)
		}
	}

	ginContext.JSON(http.StatusOK, gin.H{
		"data": notificationsList,
	})
}

/*
MarkNotificationAsRead marks a specific notification as read.
*/
func (handler *NotificationsHandler) MarkNotificationAsRead(ginContext *gin.Context) {
	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)
	notificationID := ginContext.Param("id")

	if handler.DB == nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Database unavailable"})
		return
	}

	_, updateError := handler.DB.Exec(
		ginContext.Request.Context(),
		`UPDATE notifications SET is_read = true WHERE id = $1 AND user_id = $2`,
		notificationID, userID,
	)
	if updateError != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Failed updating notification: " + updateError.Error()})
		return
	}

	ginContext.JSON(http.StatusOK, gin.H{"message": "Notification marked as read"})
}

/*
MarkJobNotificationsAsRead marks all unread notifications linked to the specified job ID for the authenticated user as read.
*/
func (handler *NotificationsHandler) MarkJobNotificationsAsRead(ginContext *gin.Context) {
	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)
	jobID := strings.TrimSpace(ginContext.Param("job_id"))
	if jobID == "" {
		ginContext.JSON(http.StatusBadRequest, gin.H{"error": "job_id is required"})
		return
	}

	if handler.DB == nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Database unavailable"})
		return
	}

	_, updateError := handler.DB.Exec(
		ginContext.Request.Context(),
		`UPDATE notifications SET is_read = true WHERE user_id = $1 AND job_id = $2 AND is_read = false`,
		userID, jobID,
	)
	if updateError != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Failed updating job notifications: " + updateError.Error()})
		return
	}

	ginContext.JSON(http.StatusOK, gin.H{"message": "Job notifications marked as read"})
}

/*
MarkAllNotificationsAsRead marks all unread notifications for the user as read.
*/
func (handler *NotificationsHandler) MarkAllNotificationsAsRead(ginContext *gin.Context) {
	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)

	if handler.DB == nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Database unavailable"})
		return
	}

	_, updateError := handler.DB.Exec(
		ginContext.Request.Context(),
		`UPDATE notifications SET is_read = true WHERE user_id = $1`,
		userID,
	)
	if updateError != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Failed updating notifications: " + updateError.Error()})
		return
	}

	ginContext.JSON(http.StatusOK, gin.H{"message": "All notifications marked as read"})
}

/*
GetUnreadNotificationsCount returns the number of unread notifications for the user.
*/
func (handler *NotificationsHandler) GetUnreadNotificationsCount(ginContext *gin.Context) {
	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)

	if handler.DB == nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Database unavailable"})
		return
	}

	var unreadCount int
	queryError := handler.DB.QueryRow(
		ginContext.Request.Context(),
		`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND is_read = false`,
		userID,
	).Scan(&unreadCount)
	if queryError != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Failed counting unread notifications: " + queryError.Error()})
		return
	}

	ginContext.JSON(http.StatusOK, gin.H{"unread_count": unreadCount})
}

/*
RegisterFCMToken persists the device's FCM registration token for the authenticated
user so the backend can deliver push notifications to their Android device.
An empty token clears the stored value, effectively opting the device out.
*/
func (handler *NotificationsHandler) RegisterFCMToken(ginContext *gin.Context) {
	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)

	var requestBody struct {
		FCMToken string `json:"fcm_token"`
	}
	if bindErr := ginContext.ShouldBindJSON(&requestBody); bindErr != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	if handler.DB == nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Database unavailable"})
		return
	}

	_, updateError := handler.DB.Exec(
		ginContext.Request.Context(),
		`UPDATE users SET fcm_token = $1 WHERE id = $2`,
		requestBody.FCMToken,
		userID,
	)
	if updateError != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Failed saving FCM token: " + updateError.Error()})
		return
	}

	ginContext.JSON(http.StatusOK, gin.H{"message": "FCM token registered"})
}

