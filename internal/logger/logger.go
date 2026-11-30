package logger

import (
	"fmt"
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type Logger struct {
	logger *zap.SugaredLogger
	isDev  bool
}

var global *Logger

type LogLevel string

const (
	DebugLevel LogLevel = "debug"
	InfoLevel  LogLevel = "info"
	WarnLevel  LogLevel = "warn"
	ErrorLevel LogLevel = "error"
	FatalLevel LogLevel = "fatal"
)

func Init(isDevelopment bool) error {
	var config zap.Config

	if isDevelopment {
		config = zap.NewDevelopmentConfig()
		config.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
		config.EncoderConfig.TimeKey = "timestamp"
		config.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	} else {
		config = zap.NewProductionConfig()
		config.EncoderConfig.TimeKey = "timestamp"
		config.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	}

	logger, err := config.Build()
	if err != nil {
		return err
	}

	defer logger.Sync()

	global = &Logger{
		logger: logger.Sugar(),
		isDev:  isDevelopment,
	}

	return nil
}

func Get() *Logger {
	if global == nil {
		// Fallback logger if Init wasn't called
		logger := zap.NewExample().Sugar()
		global = &Logger{
			logger: logger,
			isDev:  os.Getenv("ENV") == "development",
		}
	}
	return global
}

// Log methods with context
func (l *Logger) Debug(msg string, keysAndValues ...interface{}) {
	if l.isDev {
		l.logger.Debugw(msg, keysAndValues...)
	}
}

func (l *Logger) Info(msg string, keysAndValues ...interface{}) {
	l.logger.Infow(msg, keysAndValues...)
}

func (l *Logger) Warn(msg string, keysAndValues ...interface{}) {
	l.logger.Warnw(msg, keysAndValues...)
}

func (l *Logger) Error(msg string, keysAndValues ...interface{}) {
	l.logger.Errorw(msg, keysAndValues...)
}

func (l *Logger) Fatal(msg string, keysAndValues ...interface{}) {
	l.logger.Fatalw(msg, keysAndValues...)
}

// Log with struct
func (l *Logger) DebugStruct(msg string, data interface{}) {
	if l.isDev {
		l.logger.Debugw(msg, "data", fmt.Sprintf("%+v", data))
	}
}

func (l *Logger) InfoStruct(msg string, data interface{}) {
	l.logger.Infow(msg, "data", fmt.Sprintf("%+v", data))
}

func (l *Logger) ErrorStruct(msg string, data interface{}) {
	l.logger.Errorw(msg, "data", fmt.Sprintf("%+v", data))
}

// Log HTTP requests
func (l *Logger) LogHTTPRequest(method, path string, statusCode int, latencyMs float64, keysAndValues ...interface{}) {
	args := append([]interface{}{
		"method", method,
		"path", path,
		"status_code", statusCode,
		"latency_ms", latencyMs,
	}, keysAndValues...)

	if statusCode >= 500 {
		l.logger.Errorw("HTTP request", args...)
	} else if statusCode >= 400 {
		l.logger.Warnw("HTTP request", args...)
	} else {
		l.logger.Infow("HTTP request", args...)
	}
}

// Log with error
func (l *Logger) ErrorWithStack(msg string, err error, keysAndValues ...interface{}) {
	args := append([]interface{}{
		"error", err.Error(),
	}, keysAndValues...)

	if l.isDev {
		args = append(args, "stack", fmt.Sprintf("%+v", err))
	}

	l.logger.Errorw(msg, args...)
}

// Log sensitive data (development only)
func (l *Logger) DebugSensitive(msg string, keysAndValues ...interface{}) {
	if l.isDev {
		l.logger.Debugw("[SENSITIVE] "+msg, keysAndValues...)
	}
}

// Log authentication events
func (l *Logger) LogAuth(event string, userID, email string, success bool, keysAndValues ...interface{}) {
	args := append([]interface{}{
		"event", event,
		"user_id", userID,
		"email", email,
		"success", success,
	}, keysAndValues...)

	if success {
		l.logger.Infow("Auth event", args...)
	} else {
		l.logger.Warnw("Auth event", args...)
	}
}

// Log database operations
func (l *Logger) LogDB(operation string, duration float64, keysAndValues ...interface{}) {
	args := append([]interface{}{
		"operation", operation,
		"duration_ms", duration,
	}, keysAndValues...)

	l.logger.Infow("DB operation", args...)
}

// Shortcut functions using global logger
func Debug(msg string, keysAndValues ...interface{}) {
	Get().Debug(msg, keysAndValues...)
}

func Info(msg string, keysAndValues ...interface{}) {
	Get().Info(msg, keysAndValues...)
}

func Warn(msg string, keysAndValues ...interface{}) {
	Get().Warn(msg, keysAndValues...)
}

func Error(msg string, keysAndValues ...interface{}) {
	Get().Error(msg, keysAndValues...)
}

func Fatal(msg string, keysAndValues ...interface{}) {
	Get().Fatal(msg, keysAndValues...)
}

func ErrorWithStack(msg string, err error, keysAndValues ...interface{}) {
	Get().ErrorWithStack(msg, err, keysAndValues...)
}

func LogHTTPRequest(method, path string, statusCode int, latencyMs float64, keysAndValues ...interface{}) {
	Get().LogHTTPRequest(method, path, statusCode, latencyMs, keysAndValues...)
}

func LogAuth(event string, userID, email string, success bool, keysAndValues ...interface{}) {
	Get().LogAuth(event, userID, email, success, keysAndValues...)
}

func LogDB(operation string, duration float64, keysAndValues ...interface{}) {
	Get().LogDB(operation, duration, keysAndValues...)
}

func DebugSensitive(msg string, keysAndValues ...interface{}) {
	Get().DebugSensitive(msg, keysAndValues...)
}
