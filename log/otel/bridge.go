package otel

import (
	"context"

	"go.opentelemetry.io/contrib/bridges/otelzap"
	sdklog "go.opentelemetry.io/otel/sdk/log"

	gclog "github.com/MosaviOrg/Mosavi-Go-Common/log"
)

// Bridge returns a combined log.Option that wraps two things:
//  1. inject otelzap.Core through log.WithExtraCore so that zap logs are also output to OTel
//  2. register LoggerProvider.Shutdown through log.WithShutdown, triggered by the parent package's log.Shutdown
//
// Importing this subpackage brings in the otelzap dependency; without it the parent log package has zero otelzap dependencies.
//
// Calling Bridge() several times injects several cores; once is usually enough.
func Bridge(opts ...BridgeOption) gclog.Option {
	cfg := &bridgeConfig{}
	for _, opt := range opts {
		opt(cfg)
	}

	// If no Provider is injected one is created internally (no Processor by default, i.e. a no-op;
	// callers usually supply their own Provider with an OTLP Exporter)
	provider := cfg.provider
	if provider == nil {
		provider = sdklog.NewLoggerProvider()
	}

	core := otelzap.NewCore(
		cfg.serviceName,
		otelzap.WithLoggerProvider(provider),
	)

	// Merge the two parent-package Options into one and return it; they are applied in order in the caller's Init
	return func(c *gclog.Config) {
		gclog.WithExtraCore(core)(c)
		gclog.WithShutdown(func(ctx context.Context) error {
			return provider.Shutdown(ctx)
		})(c)
	}
}
