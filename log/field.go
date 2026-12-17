package log

import (
	"time"

	"go.uber.org/zap"
)

// Field key constants (aligned with OTel attribute naming)
const (
	TraceIDKey     = "trace.id"
	RootTraceIDKey = "root.trace.id"
)

// Field is a type alias of zap.Field
// Reusing the zap type gives type safety + compile-time checks; callers gain no extra dependency (the log package always has zap)
type Field = zap.Field

// String is a string field
func String(key, val string) Field {
	return zap.String(key, val)
}

// Int is an int field
func Int(key string, val int) Field {
	return zap.Int(key, val)
}

// Int64 is an int64 field
func Int64(key string, val int64) Field {
	return zap.Int64(key, val)
}

// Float64 is a float64 field
func Float64(key string, val float64) Field {
	return zap.Float64(key, val)
}

// Bool is a boolean field
func Bool(key string, val bool) Field {
	return zap.Bool(key, val)
}

// Duration is a duration field
func Duration(key string, val time.Duration) Field {
	return zap.Duration(key, val)
}

// Time is a time field
func Time(key string, val time.Time) Field {
	return zap.Time(key, val)
}

// Any is a field of any type (uses reflection internally, so it is slightly slower than the typed factories)
func Any(key string, val any) Field {
	return zap.Any(key, val)
}

// ErrorField is an error field; the key is fixed to "error"
func ErrorField(err error) Field {
	return zap.Error(err)
}
