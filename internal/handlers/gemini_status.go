package handlers

import (
	"strings"
	"sync"
	"time"
)

var (
	geminiMu           sync.RWMutex
	geminiBlockedUntil time.Time
)

// IsGeminiBlocked checks if Gemini is currently blocked due to quota/credit exhaustion.
func IsGeminiBlocked() bool {
	geminiMu.RLock()
	defer geminiMu.RUnlock()
	return time.Now().Before(geminiBlockedUntil)
}

// BlockGemini blocks Gemini requests for a specified duration (e.g. 30 minutes).
func BlockGemini(duration time.Duration) {
	geminiMu.Lock()
	defer geminiMu.Unlock()
	geminiBlockedUntil = time.Now().Add(duration)
}

// UnblockGemini manually unblocks Gemini requests.
func UnblockGemini() {
	geminiMu.Lock()
	defer geminiMu.Unlock()
	geminiBlockedUntil = time.Time{}
}

// CheckAndBlockGemini checks if the API response indicates a quota/rate limit error,
// and if so, blocks Gemini for 30 minutes. Returns true if blocked.
func CheckAndBlockGemini(statusCode int, responseBody []byte) bool {
	isQuotaError := statusCode == 429
	if !isQuotaError && statusCode != 200 {
		bodyStr := strings.ToLower(string(responseBody))
		if strings.Contains(bodyStr, "quota") || 
		   strings.Contains(bodyStr, "exhausted") || 
		   strings.Contains(bodyStr, "limit") || 
		   strings.Contains(bodyStr, "credit") ||
		   strings.Contains(bodyStr, "resource_exhausted") {
			isQuotaError = true
		}
	}

	if isQuotaError {
		BlockGemini(30 * time.Minute)
		return true
	}
	
	// If the request was successful, ensure we are not blocked
	if statusCode == 200 {
		UnblockGemini()
	}
	return false
}
