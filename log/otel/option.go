// Package otel provides the OTel bridge for the parent log package
//
// Importing this subpackage lets you inject otelzap.Core into the parent log package; without it the parent package has zero otelzap dependencies.
// Verify with go list -deps ./log: otelzap should not show up for the parent package.
//
// Usage (import it only in services that need OTel, e.g. Mosavi-Group-Service):
//
//	import (
//	    gclog "github.com/MosaviOrg/Mosavi-Go-Common/log"
//	    gclogotel "github.com/MosaviOrg/Mosavi-Go-Common/log/otel"
//	)
//	gclog.Init(
//	    gclog.WithLevelString("info"),
//	    gclogotel.Bridge(gclogotel.WithServiceName("my-service")),
//	)
package otel

import (
	sdklog "go.opentelemetry.io/otel/sdk/log"
)

// bridgeConfig is the internal configuration; modify it through BridgeOptions
type bridgeConfig struct {
	provider    *sdklog.LoggerProvider
	serviceName string
}

// BridgeOption is a functional option (distinct from log.Option; used inside Bridge)
type BridgeOption func(*bridgeConfig)

// WithLoggerProvider injects an external LoggerProvider
// When not specified, Bridge creates sdklog.NewLoggerProvider() internally and shuts it down on Shutdown
func WithLoggerProvider(p *sdklog.LoggerProvider) BridgeOption {
	return func(c *bridgeConfig) {
		c.provider = p
	}
}

// WithServiceName sets the instrumentation name of otelzap.NewCore
// Default is an empty string (otelzap falls back to the caller's module path)
func WithServiceName(name string) BridgeOption {
	return func(c *bridgeConfig) {
		c.serviceName = name
	}
}
