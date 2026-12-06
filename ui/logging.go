package ui

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// logFileName is the name of the log file in the state directory.
const logFileName = "alviss.log"

// requestLog writes the log file. Without debug logging it records only the
// method, the status and the duration of each request; with debug logging
// also the effective request and the response, masked (PRIV-003).
type requestLog struct {
	// path is the log file, empty to log nothing.
	path   string
	level  slog.LevelVar
	logger *slog.Logger
}

// logEntry is what is logged of a request: its content only while debug
// logging is enabled, already masked according to SEC-012.
type logEntry struct {
	// api, request, environment and chain name what was sent; chain is
	// empty for a request sent on its own.
	api         string
	request     string
	environment string
	chain       string
	method      string
	state       string
	status      int
	durationUS  int64
	effective   string
	headers     []viewHeader
	body        string
}

// setDebug switches debug logging on or off.
func (log *requestLog) setDebug(debug bool) {
	if debug {
		log.level.Set(slog.LevelDebug)
	} else {
		log.level.Set(slog.LevelInfo)
	}
}

// debug reports whether request and response content is logged.
func (log *requestLog) debug() bool {
	return log.level.Level() <= slog.LevelDebug
}

// write logs entry. The log file is opened on first use; if it cannot be
// written, nothing is logged.
func (log *requestLog) write(entry logEntry) {
	if log.path == "" {
		return
	}
	if log.logger == nil {
		if err := os.MkdirAll(filepath.Dir(log.path), 0o700); err != nil {
			return
		}
		file, err := os.OpenFile(log.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		log.logger = slog.New(slog.NewTextHandler(file, &slog.HandlerOptions{Level: &log.level}))
	}
	attributes := []any{"api", entry.api, "request", entry.request, "environment", entry.environment}
	if entry.chain != "" {
		attributes = append(attributes, "chain", entry.chain)
	}
	attributes = append(attributes, "method", entry.method, "state", entry.state, "status", entry.status, "duration_us", entry.durationUS)
	log.logger.Info("request", attributes...)
	if !log.debug() {
		return
	}
	var headers strings.Builder
	for _, header := range entry.headers {
		headers.WriteString(header.Name + ": " + header.Value + "\n")
	}
	log.logger.Debug("request content", "effective_request", entry.effective, "response_headers", headers.String(), "response_body", entry.body)
}
