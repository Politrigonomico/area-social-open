// Package devlogger provides an in-memory ring buffer logger for the dev panel.
// It captures HTTP requests and application errors without requiring external dependencies.
package devlogger

import (
	"fmt"
	"log"
	"runtime"
	"sort"
	"sync"
	"time"
)

// LogLevel represents the severity of a log entry.
type LogLevel string

const (
	LevelInfo    LogLevel = "INFO"
	LevelWarn    LogLevel = "WARN"
	LevelError   LogLevel = "ERROR"
	LevelSuccess LogLevel = "SUCCESS"
	LevelDebug   LogLevel = "DEBUG"

	// Ring buffer sizes
	MaxRequests = 200
	MaxAppLogs  = 300
)

// LogSequenceItem represents a unified request or app log in the trace
type LogSequenceItem struct {
	Timestamp string            `json:"timestamp"`
	Type      string            `json:"type"` // "REQUEST" or "APP_LOG"
	Message   string            `json:"message"`
	Details   map[string]string `json:"details,omitempty"`
}

// Callback invoked when a LevelError is logged or a Server Error (HTTP >= 500) is caught
var OnErrorCallback func(errMessage string, logs []LogSequenceItem)

// RequestEntry captures an HTTP request/response cycle.
type RequestEntry struct {
	Timestamp  time.Time
	Method     string
	Path       string
	StatusCode int
	Latency    time.Duration
	IP         string
	UserAgent  string
	UserEmail  string
	Error      string // non-empty if an error occurred
}

// AppLogEntry captures an application-level event or error.
type AppLogEntry struct {
	Timestamp time.Time
	Level     LogLevel
	Message   string
	File      string
	Line      int
	Extra     map[string]string
}

// RingBuffer is a fixed-size thread-safe ring buffer.
type ringBuffer[T any] struct {
	mu    sync.RWMutex
	items []T
	head  int
	count int
	cap   int
}

func newRingBuffer[T any](capacity int) *ringBuffer[T] {
	return &ringBuffer[T]{
		items: make([]T, capacity),
		cap:   capacity,
	}
}

func (r *ringBuffer[T]) Push(item T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items[r.head] = item
	r.head = (r.head + 1) % r.cap
	if r.count < r.cap {
		r.count++
	}
}

// All returns items in chronological order (oldest first).
func (r *ringBuffer[T]) All() []T {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.count == 0 {
		return nil
	}
	result := make([]T, r.count)
	if r.count < r.cap {
		copy(result, r.items[:r.count])
	} else {
		// Buffer is full: read from head (oldest) to head-1 (newest)
		n := copy(result, r.items[r.head:])
		copy(result[n:], r.items[:r.head])
	}
	return result
}

// Latest returns the last N items in chronological order.
func (r *ringBuffer[T]) Latest(n int) []T {
	all := r.All()
	if len(all) <= n {
		return all
	}
	return all[len(all)-n:]
}

func (r *ringBuffer[T]) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.count
}

// ---- Global logger instance ----

// Logger is the global dev logger singleton.
var Logger = &DevLogger{
	requests: newRingBuffer[RequestEntry](MaxRequests),
	appLogs:  newRingBuffer[AppLogEntry](MaxAppLogs),
	startedAt: time.Now(),
}

// DevLogger is the main logger struct.
type DevLogger struct {
	requests  *ringBuffer[RequestEntry]
	appLogs   *ringBuffer[AppLogEntry]
	startedAt time.Time

	mu           sync.RWMutex
	totalReqs    int64
	totalErrors  int64
	totalSuccess int64
}

// LogRequest records an HTTP request entry.
func (l *DevLogger) LogRequest(entry RequestEntry) {
	l.mu.Lock()
	l.totalReqs++
	isError := entry.StatusCode >= 500
	if isError {
		l.totalErrors++
	} else if entry.StatusCode < 400 {
		l.totalSuccess++
	}
	l.mu.Unlock()
	l.requests.Push(entry)

	// If it's a server error, also log it as an AppLogEntry so it appears in the logs and errors tabs
	if isError {
		errMsg := entry.Error
		if errMsg == "" {
			errMsg = fmt.Sprintf("Error HTTP %d al acceder a %s %s", entry.StatusCode, entry.Method, entry.Path)
		} else {
			errMsg = fmt.Sprintf("Error HTTP %d en %s %s: %s", entry.StatusCode, entry.Method, entry.Path, entry.Error)
		}
		
		l.appLogs.Push(AppLogEntry{
			Timestamp: entry.Timestamp,
			Level:     LevelError,
			Message:   errMsg,
			File:      "middleware.go",
			Line:      33,
			Extra: map[string]string{
				"ip":       entry.IP,
				"método":   entry.Method,
				"ruta":     entry.Path,
				"estado":   fmt.Sprintf("%d", entry.StatusCode),
				"latencia": fmt.Sprintf("%.2fms", float64(entry.Latency.Microseconds())/1000),
				"usuario":  entry.UserEmail,
			},
		})

		if OnErrorCallback != nil {
			go func(msg string, seq []LogSequenceItem) {
				OnErrorCallback(msg, seq)
			}(errMsg, l.GetRecentLogSequence())
		}
	}

	// Print request to stdout
	log.Printf("[REQ] %s %s | Status: %d | Latency: %s | IP: %s | User: %s",
		entry.Method, entry.Path, entry.StatusCode, entry.Latency, entry.IP, entry.UserEmail)
}


// Log records an application event.
func (l *DevLogger) Log(level LogLevel, message string, extra ...map[string]string) {
	_, file, line, _ := runtime.Caller(1)
	// Trim to last two path components for brevity
	short := file
	for i := len(file) - 1; i > 0; i-- {
		if file[i] == '/' || file[i] == '\\' {
			short = file[i+1:]
			break
		}
	}
	var extraMap map[string]string
	if len(extra) > 0 {
		extraMap = extra[0]
	}
	l.appLogs.Push(AppLogEntry{
		Timestamp: time.Now(),
		Level:     level,
		Message:   message,
		File:      short,
		Line:      line,
		Extra:     extraMap,
	})
	if level == LevelError {
		l.mu.Lock()
		l.totalErrors++
		l.mu.Unlock()

		if OnErrorCallback != nil {
			go func(msg string, seq []LogSequenceItem) {
				OnErrorCallback(msg, seq)
			}(message, l.GetRecentLogSequence())
		}
	}

	// Print log event to stdout
	log.Printf("[%s] [%s:%d] %s", level, short, line, message)
}

// Info logs an informational message.
func (l *DevLogger) Info(msg string, extra ...map[string]string) {
	l.Log(LevelInfo, msg, extra...)
}

// Warn logs a warning.
func (l *DevLogger) Warn(msg string, extra ...map[string]string) {
	l.Log(LevelWarn, msg, extra...)
}

// Error logs an error.
func (l *DevLogger) Error(msg string, extra ...map[string]string) {
	l.Log(LevelError, msg, extra...)
}

// Success logs a success event.
func (l *DevLogger) Success(msg string, extra ...map[string]string) {
	l.Log(LevelSuccess, msg, extra...)
}

// Requests returns the last N HTTP request entries (newest first).
func (l *DevLogger) Requests(n int) []RequestEntry {
	entries := l.requests.Latest(n)
	// Reverse so newest is first
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return entries
}

// AppLogs returns the last N app log entries (newest first).
func (l *DevLogger) AppLogs(n int) []AppLogEntry {
	entries := l.appLogs.Latest(n)
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return entries
}

// Errors returns only ERROR-level entries (newest first).
func (l *DevLogger) Errors(n int) []AppLogEntry {
	all := l.appLogs.All()
	var errors []AppLogEntry
	for i := len(all) - 1; i >= 0 && len(errors) < n; i-- {
		if all[i].Level == LevelError {
			errors = append(errors, all[i])
		}
	}
	return errors
}

// Clear resets all buffers and stats.
func (l *DevLogger) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.totalReqs = 0
	l.totalErrors = 0
	l.totalSuccess = 0
	l.requests = newRingBuffer[RequestEntry](MaxRequests)
	l.appLogs = newRingBuffer[AppLogEntry](MaxAppLogs)
}

// GetRecentLogSequence collects last 10 unified logs sorted chronologically
func (l *DevLogger) GetRecentLogSequence() []LogSequenceItem {
	var seq []LogSequenceItem

	// Get app logs
	appLogs := l.appLogs.All()
	for _, entry := range appLogs {
		seq = append(seq, LogSequenceItem{
			Timestamp: entry.Timestamp.Format("2006-01-02 15:04:05.000"),
			Type:      "APP_LOG",
			Message:   fmt.Sprintf("[%s] [%s:%d] %s", entry.Level, entry.File, entry.Line, entry.Message),
			Details:   entry.Extra,
		})
	}

	// Get requests
	reqs := l.requests.All()
	for _, entry := range reqs {
		seq = append(seq, LogSequenceItem{
			Timestamp: entry.Timestamp.Format("2006-01-02 15:04:05.000"),
			Type:      "REQUEST",
			Message:   fmt.Sprintf("%s %s -> Status: %d | Latency: %.2fms | User: %s", entry.Method, entry.Path, entry.StatusCode, float64(entry.Latency.Microseconds())/1000, entry.UserEmail),
		})
	}

	// Sort chronologically
	sort.Slice(seq, func(i, j int) bool {
		return seq[i].Timestamp < seq[j].Timestamp
	})

	// Take the last 10
	if len(seq) > 10 {
		seq = seq[len(seq)-10:]
	}

	return seq
}

// Stats returns summary statistics.
type Stats struct {
	TotalRequests int64
	TotalErrors   int64
	TotalSuccess  int64
	Uptime        string
	GoRoutines    int
	MemAllocMB    float64
	StartedAt     time.Time
}

func (l *DevLogger) Stats() Stats {
	l.mu.RLock()
	defer l.mu.RUnlock()

	uptime := time.Since(l.startedAt)
	hours := int(uptime.Hours())
	minutes := int(uptime.Minutes()) % 60
	seconds := int(uptime.Seconds()) % 60
	uptimeStr := fmt.Sprintf("%dh %dm %ds", hours, minutes, seconds)

	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	return Stats{
		TotalRequests: l.totalReqs,
		TotalErrors:   l.totalErrors,
		TotalSuccess:  l.totalSuccess,
		Uptime:        uptimeStr,
		GoRoutines:    runtime.NumGoroutine(),
		MemAllocMB:    float64(memStats.Alloc) / 1024 / 1024,
		StartedAt:     l.startedAt,
	}
}
