package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"taskflow/internal/middleware"
	"taskflow/internal/repository"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type TaskHandler struct {
	tasks    *repository.TaskRepo
	projects *repository.ProjectRepo
}

func NewTaskHandler(tasks *repository.TaskRepo, projects *repository.ProjectRepo) *TaskHandler {
	return &TaskHandler{tasks: tasks, projects: projects}
}

func (h *TaskHandler) List(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserIDFromCtx(r.Context())
	projectID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}

	accessible, err := h.projects.IsAccessible(r.Context(), projectID, userID)
	if err != nil || !accessible {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	filters := repository.TaskFilters{
		Status:     r.URL.Query().Get("status"),
		AssigneeID: r.URL.Query().Get("assignee"),
	}

	tasks, err := h.tasks.ListByProject(r.Context(), projectID, filters)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

type createTaskRequest struct {
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Status      string  `json:"status"`
	Priority    string  `json:"priority"`
	AssigneeID  *string `json:"assignee_id"`
	DueDate     *string `json:"due_date"`
}

func (h *TaskHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserIDFromCtx(r.Context())
	projectID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}

	accessible, err := h.projects.IsAccessible(r.Context(), projectID, userID)
	if err != nil || !accessible {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	var req createTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	fields := map[string]string{}
	if strings.TrimSpace(req.Title) == "" {
		fields["title"] = "is required"
	}
	if req.Status == "" {
		req.Status = "todo"
	} else if !validStatus(req.Status) {
		fields["status"] = "must be todo, in_progress, or done"
	}
	if req.Priority == "" {
		req.Priority = "medium"
	} else if !validPriority(req.Priority) {
		fields["priority"] = "must be low, medium, or high"
	}
	if len(fields) > 0 {
		writeValidationError(w, fields)
		return
	}

	var assigneeID *uuid.UUID
	if req.AssigneeID != nil && *req.AssigneeID != "" {
		parsed, err := uuid.Parse(*req.AssigneeID)
		if err != nil {
			writeValidationError(w, map[string]string{"assignee_id": "invalid UUID"})
			return
		}
		assigneeID = &parsed
	}

	var dueDate *time.Time
	if req.DueDate != nil && *req.DueDate != "" {
		t, err := time.Parse("2006-01-02", *req.DueDate)
		if err != nil {
			writeValidationError(w, map[string]string{"due_date": "must be YYYY-MM-DD"})
			return
		}
		dueDate = &t
	}

	task, err := h.tasks.Create(r.Context(), projectID, userID,
		req.Title, req.Description, req.Status, req.Priority,
		assigneeID, dueDate,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

type updateTaskRequest struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Status      *string `json:"status"`
	Priority    *string `json:"priority"`
	AssigneeID  *string `json:"assignee_id"` // empty string = clear
	DueDate     *string `json:"due_date"`    // empty string = clear
}

func (h *TaskHandler) Update(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserIDFromCtx(r.Context())
	taskID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid task id")
		return
	}

	task, err := h.tasks.GetByID(r.Context(), taskID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	// Check user has access to the project
	accessible, err := h.projects.IsAccessible(r.Context(), task.ProjectID, userID)
	if err != nil || !accessible {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	var req updateTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	fields := map[string]string{}
	if req.Status != nil && !validStatus(*req.Status) {
		fields["status"] = "must be todo, in_progress, or done"
	}
	if req.Priority != nil && !validPriority(*req.Priority) {
		fields["priority"] = "must be low, medium, or high"
	}
	if len(fields) > 0 {
		writeValidationError(w, fields)
		return
	}

	in := repository.UpdateTaskInput{
		Title:       req.Title,
		Description: req.Description,
		Status:      req.Status,
		Priority:    req.Priority,
	}

	if req.AssigneeID != nil {
		if *req.AssigneeID == "" {
			in.ClearAssign = true
		} else {
			parsed, err := uuid.Parse(*req.AssigneeID)
			if err != nil {
				writeValidationError(w, map[string]string{"assignee_id": "invalid UUID"})
				return
			}
			in.AssigneeID = &parsed
		}
	}

	if req.DueDate != nil {
		if *req.DueDate == "" {
			in.ClearDue = true
		} else {
			t, err := time.Parse("2006-01-02", *req.DueDate)
			if err != nil {
				writeValidationError(w, map[string]string{"due_date": "must be YYYY-MM-DD"})
				return
			}
			in.DueDate = &t
		}
	}

	updated, err := h.tasks.Update(r.Context(), taskID, in)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *TaskHandler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserIDFromCtx(r.Context())
	taskID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid task id")
		return
	}

	task, err := h.tasks.GetByID(r.Context(), taskID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	// Only project owner or task creator may delete
	project, err := h.projects.GetByID(r.Context(), task.ProjectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if project.OwnerID != userID && task.CreatorID != userID {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	if err := h.tasks.Delete(r.Context(), taskID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validStatus(s string) bool {
	return s == "todo" || s == "in_progress" || s == "done"
}

func validPriority(p string) bool {
	return p == "low" || p == "medium" || p == "high"
}
