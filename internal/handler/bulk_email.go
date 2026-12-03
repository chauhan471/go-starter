package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/mailer"
	"go-starter/internal/response"
	"go-starter/internal/service"
	"go-starter/internal/ws"
)

const maxCSVBytes = 10 << 20 // 10 MiB

// BulkEmailHandler serves bulk email submission, job progress polling, and WebSocket tracking.
type BulkEmailHandler struct {
	service *service.BulkEmailService
	hub     *ws.Hub
}

// NewBulkEmailHandler creates a BulkEmailHandler.
func NewBulkEmailHandler(svc *service.BulkEmailService, hub *ws.Hub) *BulkEmailHandler {
	return &BulkEmailHandler{
		service: svc,
		hub:     hub,
	}
}

// SendBulkEmails handles POST /send-bulk-emails (multipart/form-data: file + message).
func (h *BulkEmailHandler) SendBulkEmails(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxCSVBytes)

	message := strings.TrimSpace(c.PostForm("message"))
	if message == "" {
		response.Error(c, apperror.BadRequest("message field is required"))
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.Error(c, apperror.BadRequest("csv file is required in form field 'file'"))
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		response.Error(c, apperror.BadRequest("unable to open uploaded csv file"))
		return
	}
	defer func() { _ = file.Close() }()

	emails, err := mailer.ParseEmailsCSV(file)
	if err != nil {
		response.Error(c, err)
		return
	}

	prog, err := h.service.CreateJob(c.Request.Context(), message, emails)
	if err != nil {
		response.Error(c, err)
		return
	}

	c.JSON(http.StatusAccepted, response.SuccessEnvelope{Data: prog})
}

// GetJob handles GET /jobs/:job_id and returns the current progress of the job.
func (h *BulkEmailHandler) GetJob(c *gin.Context) {
	jobID, err := uuid.Parse(strings.TrimSpace(c.Param("job_id")))
	if err != nil {
		response.Error(c, apperror.BadRequest("job_id must be a valid UUID"))
		return
	}

	prog, err := h.service.GetJobProgress(c.Request.Context(), jobID)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.OK(c, prog)
}

// StreamJobProgress handles GET /ws/jobs/:job_id to stream live progress updates for a job.
func (h *BulkEmailHandler) StreamJobProgress(c *gin.Context) {
	jobID, err := uuid.Parse(strings.TrimSpace(c.Param("job_id")))
	if err != nil {
		response.Error(c, apperror.BadRequest("job_id must be a valid UUID"))
		return
	}

	initial, err := h.service.GetJobProgress(c.Request.Context(), jobID)
	if err != nil {
		response.Error(c, err)
		return
	}

	conn, err := ws.Upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	h.hub.SubscribeJob(jobID.String(), conn, &initial)
}

// StreamDashboard handles GET /ws/dashboard to stream live progress updates across all jobs.
func (h *BulkEmailHandler) StreamDashboard(c *gin.Context) {
	conn, err := ws.Upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	h.hub.SubscribeDashboard(conn)
}
