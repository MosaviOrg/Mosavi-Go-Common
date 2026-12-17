package log

// Package-level convenience functions (no trace; they mirror the 10 methods of ContextLogger)
//
// Suitable for scenarios without a request context (e.g. main / startup / background tasks)
// On HTTP / RPC request paths, injecting the trace explicitly with WithTraceIds(traceId, rootTraceId) is recommended

func Debug(args ...any) {
	loggerSnapshot().Sugar().Debug(args...)
}

func Debugf(template string, args ...any) {
	loggerSnapshot().Sugar().Debugf(template, args...)
}

func Info(args ...any) {
	loggerSnapshot().Sugar().Info(args...)
}

func Infof(template string, args ...any) {
	loggerSnapshot().Sugar().Infof(template, args...)
}

func Warn(args ...any) {
	loggerSnapshot().Sugar().Warn(args...)
}

func Warnf(template string, args ...any) {
	loggerSnapshot().Sugar().Warnf(template, args...)
}

func Error(args ...any) {
	loggerSnapshot().Sugar().Error(args...)
}

func Errorf(template string, args ...any) {
	loggerSnapshot().Sugar().Errorf(template, args...)
}

// Fatal calls os.Exit(1)
func Fatal(args ...any) {
	loggerSnapshot().Sugar().Fatal(args...)
}

// Fatalf calls os.Exit(1)
func Fatalf(template string, args ...any) {
	loggerSnapshot().Sugar().Fatalf(template, args...)
}
