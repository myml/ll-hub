package handlers

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/gin-gonic/gin"
	"github.com/wrj97/linglong-hub/internal/database"
	"github.com/wrj97/linglong-hub/internal/model"
)

// generateTaskID 生成唯一的任务ID
func generateTaskID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// NewUploadTaskID 生成新的上传任务ID
func (h *Handlers) NewUploadTaskID(c *gin.Context) {
	// 获取当前用户
	userID, exists := c.Get("user_id")
	if !exists {
		ErrorResponse(c, ErrCodeNotAuthenticated, "not authenticated")
		return
	}

	// 解析请求体
	var req struct {
		Ref      string `json:"ref" binding:"required"`
		RepoName string `json:"repoName" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		ErrorResponse(c, ErrCodeInvalidRequest, "invalid request: "+err.Error())
		return
	}

	// 生成唯一的任务ID
	taskID, err := generateTaskID()
	if err != nil {
		ErrorResponse(c, ErrCodeInternalError, "failed to generate task ID")
		return
	}

	// 创建上传任务记录
	uploadTask := model.UploadTask{
		TaskID:   taskID,
		UserID:   userID.(int64),
		Ref:      req.Ref,
		RepoName: req.RepoName,
		Status:   "pending",
	}

	if err := database.DB.Create(&uploadTask).Error; err != nil {
		ErrorResponse(c, ErrCodeTaskCreateFailed, "failed to create upload task")
		return
	}

	// 返回任务ID
	SuccessResponse(c, gin.H{
		"id": taskID,
	})
}

// UploadTaskLayerFile 上传layer文件到上传任务
func (h *Handlers) UploadTaskLayerFile(c *gin.Context) {
	// 获取当前用户
	userID, exists := c.Get("user_id")
	if !exists {
		ErrorResponse(c, ErrCodeNotAuthenticated, "not authenticated")
		return
	}

	// 获取任务ID
	taskID := c.Param("task_id")
	if taskID == "" {
		ErrorResponse(c, ErrCodeInvalidRequest, "task_id is required")
		return
	}

	// 验证任务是否存在且属于当前用户
	var uploadTask model.UploadTask
	if err := database.DB.Where("task_id = ? AND user_id = ?", taskID, userID).First(&uploadTask).Error; err != nil {
		ErrorResponse(c, ErrCodeTaskNotFound, "upload task not found")
		return
	}

	// 检查任务状态
	if uploadTask.Status != "pending" && uploadTask.Status != "uploading" {
		ErrorResponse(c, ErrCodeTaskInvalidState, "task is not in a state that accepts uploads")
		return
	}

	// 获取上传的文件
	file, err := c.FormFile("file")
	if err != nil {
		ErrorResponse(c, ErrCodeFileUploadFailed2, "failed to get uploaded file: "+err.Error())
		return
	}

	// 获取用户信息
	var user model.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		ErrorResponse(c, ErrCodeUserNotFound, "user not found")
		return
	}

	// 更新任务状态为处理中
	uploadTask.Status = "processing"
	if err := database.DB.Save(&uploadTask).Error; err != nil {
		ErrorResponse(c, ErrCodeTaskUpdateFailed, "failed to update upload task")
		return
	}

	// 调用现有的上传逻辑
	app, version, err := h.appManager.Upload(userID.(int64), user.Username, file)
	if err != nil {
		// 更新任务状态为失败
		uploadTask.Status = "failed"
		database.DB.Save(&uploadTask)
		ErrorResponse(c, ErrCodeUploadFailed, "failed to upload app: "+err.Error())
		return
	}

	// 生成唯一的watchID
	watchID, err := generateTaskID()
	if err != nil {
		ErrorResponse(c, ErrCodeInternalError, "failed to generate watch ID")
		return
	}

	// 更新任务状态为完成
	uploadTask.Status = "complete"
	uploadTask.WatchID = watchID
	if err := database.DB.Save(&uploadTask).Error; err != nil {
		ErrorResponse(c, ErrCodeTaskUpdateFailed, "failed to update upload task")
		return
	}

	// 返回成功响应
	SuccessResponse(c, gin.H{
		"watchId":    watchID,
		"app_id":     app.ID,
		"version_id": version.ID,
		"name":       app.Name,
		"version":    version.Version,
		"channel":    version.Channel,
		"arch":       version.Arch,
		"module":     version.Module,
		"commit_id":  version.CommitID,
		"size":       version.Size,
	})
}

// UploadTaskInfo 获取上传任务状态
func (h *Handlers) UploadTaskInfo(c *gin.Context) {
	// 获取当前用户
	userID, exists := c.Get("user_id")
	if !exists {
		ErrorResponse(c, ErrCodeNotAuthenticated, "not authenticated")
		return
	}

	// 获取任务ID
	taskID := c.Param("task_id")
	if taskID == "" {
		ErrorResponse(c, ErrCodeInvalidRequest, "task_id is required")
		return
	}

	// 验证任务是否存在且属于当前用户
	var uploadTask model.UploadTask
	if err := database.DB.Where("task_id = ? AND user_id = ?", taskID, userID).First(&uploadTask).Error; err != nil {
		ErrorResponse(c, ErrCodeTaskNotFound, "upload task not found")
		return
	}

	// 返回任务状态
	SuccessResponse(c, gin.H{
		"status": uploadTask.Status,
	})
}

// UploadTaskFile 上传 tgz / uab 文件到上传任务
func (h *Handlers) UploadTaskFile(c *gin.Context) {
	// 获取当前用户
	userID, exists := c.Get("user_id")
	if !exists {
		ErrorResponse(c, ErrCodeNotAuthenticated, "not authenticated")
		return
	}

	// 获取任务ID
	taskID := c.Param("task_id")
	if taskID == "" {
		ErrorResponse(c, ErrCodeInvalidRequest, "task_id is required")
		return
	}

	// 验证任务是否存在且属于当前用户
	var uploadTask model.UploadTask
	if err := database.DB.Where("task_id = ? AND user_id = ?", taskID, userID).First(&uploadTask).Error; err != nil {
		ErrorResponse(c, ErrCodeTaskNotFound, "upload task not found")
		return
	}

	// 检查任务状态
	if uploadTask.Status != "pending" && uploadTask.Status != "uploading" {
		ErrorResponse(c, ErrCodeTaskInvalidState, "task is not in a state that accepts uploads")
		return
	}

	// 获取上传的文件
	file, err := c.FormFile("file")
	if err != nil {
		ErrorResponse(c, ErrCodeFileUploadFailed2, "failed to get uploaded file: "+err.Error())
		return
	}

	// 获取用户信息
	var user model.User
	if err := database.DB.First(&user, userID).Error; err != nil {
		ErrorResponse(c, ErrCodeUserNotFound, "user not found")
		return
	}

	// 更新任务状态为处理中
	uploadTask.Status = "processing"
	if err := database.DB.Save(&uploadTask).Error; err != nil {
		ErrorResponse(c, ErrCodeTaskUpdateFailed, "failed to update upload task")
		return
	}

	// 调用现有的上传逻辑
	app, version, err := h.appManager.Upload(userID.(int64), user.Username, file)
	if err != nil {
		// 更新任务状态为失败
		uploadTask.Status = "failed"
		database.DB.Save(&uploadTask)
		ErrorResponse(c, ErrCodeUploadFailed, "failed to upload app: "+err.Error())
		return
	}

	// 生成唯一的watchID
	watchID, err := generateTaskID()
	if err != nil {
		ErrorResponse(c, ErrCodeInternalError, "failed to generate watch ID")
		return
	}

	// 更新任务状态为完成
	uploadTask.Status = "complete"
	uploadTask.WatchID = watchID
	if err := database.DB.Save(&uploadTask).Error; err != nil {
		ErrorResponse(c, ErrCodeTaskUpdateFailed, "failed to update upload task")
		return
	}

	// 返回成功响应
	SuccessResponse(c, gin.H{
		"watchId":    watchID,
		"app_id":     app.ID,
		"version_id": version.ID,
		"name":       app.Name,
		"version":    version.Version,
		"channel":    version.Channel,
		"arch":       version.Arch,
		"module":     version.Module,
		"commit_id":  version.CommitID,
		"size":       version.Size,
	})
}
