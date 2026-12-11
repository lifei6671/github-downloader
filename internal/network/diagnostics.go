package network

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// DiagnosticHosts lists the official endpoints the desktop can check.
func DiagnosticHosts() []string {
	return []string{"github.com", "api.github.com", "release-assets.githubusercontent.com"}
}

// Check is one HTTPS endpoint observation, not an attachment integrity check.
type Check struct {
	Host     string
	Status   int
	Duration time.Duration
	At       time.Time
	Error    string
}

// CheckEndpoint uses the same transport and certificate rules as business traffic.
// The CDN root may return 404: that proves an HTTPS response, not a usable asset.
func (s *Service) CheckEndpoint(ctx context.Context, host string) Check {
	result := Check{Host: host, At: time.Now()}
	path := "/"
	method := http.MethodHead
	switch host {
	case "github.com", "release-assets.githubusercontent.com":
	case "api.github.com":
		path = "/rate_limit"
		// The documented API operation is GET /rate_limit, not HEAD.
		// https://docs.github.com/en/rest/rate-limit/rate-limit
		method = http.MethodGet
	default:
		result.Error = "unsupported diagnostic host"
		return result
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "https://"+host+path, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	start := time.Now()
	res, err := s.Do(req)
	result.Duration = time.Since(start)
	result.At = time.Now()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.Status = res.StatusCode
	if err := res.Body.Close(); err != nil {
		result.Error = fmt.Sprintf("close diagnostic response: %v", err)
	}
	return result
}

// MappingEnabled reports the current application-only routing preference.
func (s *Service) MappingEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.SystemDNS
}

// SetMappingEnabled affects new connections; active downloads keep their connection.
func (s *Service) SetMappingEnabled(enabled bool) {
	s.mu.Lock()
	s.SystemDNS = !enabled
	s.mu.Unlock()
	s.transport.CloseIdleConnections()
}
