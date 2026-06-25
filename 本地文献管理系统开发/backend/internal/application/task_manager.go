package application

import (
	"sync"
	"time"

	"paper-quest/internal/application/agents"
)

// TaskStatus 任务状态
type TaskStatus struct {
	ID        string                `json:"id"`
	Type      string                `json:"type"`      // "query" | "index"
	Status    string                `json:"status"`    // "pending", "running", "completed", "failed"
	Progress  int                   `json:"progress"`  // 0-100
	Stages    []agents.StageProgress `json:"stages"`
	Results   interface{}           `json:"results,omitempty"`
	Error     string                `json:"error,omitempty"`
	CreatedAt time.Time             `json:"created_at"`
	UpdatedAt time.Time             `json:"updated_at"`
}

// TaskManager 内存中的异步任务管理器
type TaskManager struct {
	tasks map[string]*TaskStatus
	mu    sync.RWMutex
}

func NewTaskManager() *TaskManager {
	return &TaskManager{
		tasks: make(map[string]*TaskStatus),
	}
}

func (tm *TaskManager) Create(id, taskType string) *TaskStatus {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	now := time.Now()
	task := &TaskStatus{
		ID:        id,
		Type:      taskType,
		Status:    "pending",
		Progress:  0,
		Stages:    []agents.StageProgress{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	tm.tasks[id] = task
	return task
}

func (tm *TaskManager) Get(id string) *TaskStatus {
	tm.mu.RLock()
	defer tm.mu.RUnlock()
	return tm.tasks[id]
}

func (tm *TaskManager) UpdateStage(id string, stage agents.StageProgress) {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	task, ok := tm.tasks[id]
	if !ok {
		return
	}

	// 查找或追加阶段
	found := false
	for i := range task.Stages {
		if task.Stages[i].Name == stage.Name {
			task.Stages[i] = stage
			found = true
			break
		}
	}
	if !found {
		task.Stages = append(task.Stages, stage)
	}

	// 根据阶段数计算进度
	if len(task.Stages) > 0 {
		completed := 0
		for _, s := range task.Stages {
			if s.Status == "completed" {
				completed++
			}
		}
		task.Progress = (completed * 100) / 4 // 4 个阶段
		if task.Progress > 99 {
			task.Progress = 99
		}
	}

	if stage.Status == "running" {
		task.Status = "running"
	}
	task.UpdatedAt = time.Now()
}

func (tm *TaskManager) Complete(id string, results interface{}) {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	task, ok := tm.tasks[id]
	if !ok {
		return
	}
	task.Status = "completed"
	task.Progress = 100
	task.Results = results
	task.UpdatedAt = time.Now()
}

func (tm *TaskManager) Fail(id, errMsg string) {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	task, ok := tm.tasks[id]
	if !ok {
		return
	}
	task.Status = "failed"
	task.Error = errMsg
	task.UpdatedAt = time.Now()
}

func (tm *TaskManager) List() []*TaskStatus {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	var list []*TaskStatus
	for _, t := range tm.tasks {
		list = append(list, t)
	}
	// 按时间倒序
	sortTasks(list)
	return list
}

func sortTasks(list []*TaskStatus) {
	for i := 0; i < len(list)-1; i++ {
		for j := i + 1; j < len(list); j++ {
			if list[j].CreatedAt.After(list[i].CreatedAt) {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
}
