package logger

import (
	"os"
	"strings"
	"time"
)

func InitLogger() {
	// LOG_DIR: log output directory, default "log" (relative to working dir)
	logDir := strings.TrimSpace(os.Getenv("LOG_DIR"))
	if logDir == "" {
		logDir = "log"
	}

	loggerConfig := LoggerConfig{
		Mode:        os.Getenv("MODE"),
		LogDir:      logDir,
		MaxSizeMB:   100,
		MaxBackups:  10,
		MaxAgeDays:  30,
		Compress:    true,
		Console:     true,
		ShowCaller:  true,
		TimeZone:    "Asia/Shanghai",
		LogFileName: time.Now().Format("2006-01-02") + ".log",
	}

	Init(&loggerConfig)
}
