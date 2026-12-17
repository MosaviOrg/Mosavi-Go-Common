package log

import (
	"context"

	"go.uber.org/zap"
)

// ContextLogger is a chainable logger carrying trace fields
// Construct it with WithTraceId / WithTraceIds / WithContext; it has the same method set as *zap.SugaredLogger
type ContextLogger struct {
	logger *zap.Logger
}

// WithTraceId creates a ContextLogger with a single TraceId field
func WithTraceId(traceId string) *ContextLogger {
	l := loggerSnapshot().With(zap.String(TraceIDKey, traceId))
	return &ContextLogger{logger: l}
}

// WithTraceIds creates a ContextLogger with TraceId and RootTraceId fields
// traceId is written to trace.id; rootTraceId is written to root.trace.id (for cross-service correlation)
func WithTraceIds(traceId, rootTraceId string) *ContextLogger {
	l := loggerSnapshot().With(
		zap.String(TraceIDKey, traceId),
		zap.String(RootTraceIDKey, rootTraceId),
	)
	return &ContextLogger{logger: l}
}

// WithContext extracts the trace fields from ctx
//
// Default behavior as of v0.3.0: the default extractTraceIDsFromContext returns empty strings,
// so by default calling WithContext does **not** attach trace fields.
// Callers should pass the values explicitly with WithTraceId(traceId) / WithTraceIds(traceId, rootTraceId).
// Automatic extraction from a real OTel ctx is left to a later version (H2 decision B).
//
// Extension point: extractTraceIDsFromContext is a package-level var;
// unit tests can inject a mock extractor to verify the field-writing path; production code should not replace it.
//
// By design WithContext always returns a valid logger (with empty fields by default) so that callers can code uniformly.
func WithContext(ctx context.Context) *ContextLogger {
	if ctx == nil {
		return &ContextLogger{logger: loggerSnapshot()}
	}
	traceId, rootTraceId := extractTraceIDsFromContext(ctx)
	if traceId == "" && rootTraceId == "" {
		return &ContextLogger{logger: loggerSnapshot()}
	}
	fields := make([]zap.Field, 0, 2)
	if traceId != "" {
		fields = append(fields, zap.String(TraceIDKey, traceId))
	}
	if rootTraceId != "" {
		fields = append(fields, zap.String(RootTraceIDKey, rootTraceId))
	}
	return &ContextLogger{logger: loggerSnapshot().With(fields...)}
}

// extractTraceIDsFromContext default implementation: always returns empty strings (does not extract the OTel span).
//
// This var is a package-level extension point:
//   - unit tests can inject a mock extractor to verify the field-writing path of WithContext
//   - a later version that introduces real OTel ctx extraction can replace this var (H2 path A)
//
// Production code should not replace it; the parent package does not depend on the OTel SDK.
var extractTraceIDsFromContext = func(ctx context.Context) (traceId, rootTraceId string) {
	return "", ""
}

// WithFields adds fields in a chainable way
func (cl *ContextLogger) WithFields(fields ...Field) *ContextLogger {
	if len(fields) == 0 {
		return cl
	}
	return &ContextLogger{logger: cl.logger.With(fields...)}
}

// WithError attaches an error field in a chainable way (the key is fixed to "error")
func (cl *ContextLogger) WithError(err error) *ContextLogger {
	if err == nil {
		return cl
	}
	return &ContextLogger{logger: cl.logger.With(zap.Error(err))}
}

// 10 logging methods (same interface as zap.SugaredLogger)

func (cl *ContextLogger) Debug(args ...any) {
	cl.logger.Sugar().Debug(args...)
}

func (cl *ContextLogger) Debugf(template string, args ...any) {
	cl.logger.Sugar().Debugf(template, args...)
}

func (cl *ContextLogger) Info(args ...any) {
	cl.logger.Sugar().Info(args...)
}

func (cl *ContextLogger) Infof(template string, args ...any) {
	cl.logger.Sugar().Infof(template, args...)
}

func (cl *ContextLogger) Warn(args ...any) {
	cl.logger.Sugar().Warn(args...)
}

func (cl *ContextLogger) Warnf(template string, args ...any) {
	cl.logger.Sugar().Warnf(template, args...)
}

func (cl *ContextLogger) Error(args ...any) {
	cl.logger.Sugar().Error(args...)
}

func (cl *ContextLogger) Errorf(template string, args ...any) {
	cl.logger.Sugar().Errorf(template, args...)
}

// Fatal calls os.Exit(1)
func (cl *ContextLogger) Fatal(args ...any) {
	cl.logger.Sugar().Fatal(args...)
}

// Fatalf calls os.Exit(1)
func (cl *ContextLogger) Fatalf(template string, args ...any) {
	cl.logger.Sugar().Fatalf(template, args...)
}
