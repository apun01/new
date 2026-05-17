package server

import (
	"path/filepath"
	"sync"
	"time"
)

// PipelineState represents the post-processing stage for a recorded file.
type PipelineState string

const (
	PipelineCompressing PipelineState = "compressing"
	PipelineUploading   PipelineState = "uploading"
	PipelineDone        PipelineState = "done"
	PipelineFailed      PipelineState = "failed"
)

// PipelineStatus holds the current processing state for one file.
type PipelineStatus struct {
	Filename  string        `json:"filename"`
	State     PipelineState `json:"state"`
	UpdatedAt time.Time     `json:"updated_at"`
}

var (
	pipelineMu  sync.RWMutex
	pipelineMap = map[string]*PipelineStatus{}
)

// SetPipeline records the pipeline state for a file and pushes an SSE event.
func SetPipeline(filePath string, state PipelineState) {
	filename := filepath.Base(filePath)
	pipelineMu.Lock()
	pipelineMap[filename] = &PipelineStatus{
		Filename:  filename,
		State:     state,
		UpdatedAt: time.Now(),
	}
	pipelineMu.Unlock()

	if Manager != nil {
		Manager.PublishPipeline(filename, state)
	}

	// Auto-remove terminal entries after 5 minutes so stale entries don't accumulate.
	if state == PipelineDone || state == PipelineFailed {
		go func() {
			time.Sleep(5 * time.Minute)
			pipelineMu.Lock()
			if s, ok := pipelineMap[filename]; ok && s.State == state {
				delete(pipelineMap, filename)
			}
			pipelineMu.Unlock()
		}()
	}
}

// GetAllPipeline returns a snapshot of all active pipeline statuses keyed by base filename.
func GetAllPipeline() map[string]*PipelineStatus {
	pipelineMu.RLock()
	defer pipelineMu.RUnlock()
	result := make(map[string]*PipelineStatus, len(pipelineMap))
	for k, v := range pipelineMap {
		result[k] = v
	}
	return result
}
