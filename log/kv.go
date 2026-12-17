package log

import "go.uber.org/zap"

// KVLogger writes leveled lines made of a constant message and alternating key/value pairs:
//
//	log.KV().Warn("svcstream: read failed, retrying", "service", svc, "err", err)
//
// It has the method set of *slog.Logger, logsink.Logger, switchboard.Logger and relay.Logger, so it can be passed
// directly to the go-common packages:
//
//	svcstream.Consumer{..., Logger: log.KV()}
//	switchboard.Config{..., Logger: log.KV()}
//	relay.New(relay.WithLogger(log.KV()))
//
// The configured level applies: Debug lines are dropped unless the logger runs at debug.
type KVLogger struct {
	cl *ContextLogger
}

// KV returns a KVLogger on the global logger. The global logger is looked up at each call, so a KVLogger created
// before Init writes through the logger that Init installs.
func KV() KVLogger { return KVLogger{} }

// KV returns a KVLogger that carries the fields of cl (trace ids, WithFields, WithError).
func (cl *ContextLogger) KV() KVLogger { return KVLogger{cl: cl} }

func (k KVLogger) sugar() *zap.SugaredLogger {
	if k.cl == nil {
		return loggerSnapshot().Sugar()
	}
	return k.cl.logger.Sugar()
}

func (k KVLogger) Debug(msg string, keysAndValues ...any) { k.sugar().Debugw(msg, keysAndValues...) }
func (k KVLogger) Info(msg string, keysAndValues ...any)  { k.sugar().Infow(msg, keysAndValues...) }
func (k KVLogger) Warn(msg string, keysAndValues ...any)  { k.sugar().Warnw(msg, keysAndValues...) }
func (k KVLogger) Error(msg string, keysAndValues ...any) { k.sugar().Errorw(msg, keysAndValues...) }
