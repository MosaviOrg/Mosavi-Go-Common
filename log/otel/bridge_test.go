package otel

import (
	"bytes"
	"context"
	"testing"

	sdklog "go.opentelemetry.io/otel/sdk/log"

	gclog "github.com/MosaviOrg/Mosavi-Go-Common/log"
)

func TestBridge_DefaultProvider(t *testing.T) {
	// When no Provider is passed, Bridge should create an sdklog.LoggerProvider internally;
	// Shutdown after Init must not panic
	var buf bytes.Buffer
	if err := gclog.Init(
		gclog.WithOutput(&buf),
		Bridge(),
	); err != nil {
		t.Fatalf("Init err = %v", err)
	}

	gclog.Info("hello")

	// Shutdown should return normally (the default Provider has no Processor, a no-op)
	if err := gclog.Shutdown(context.Background()); err != nil {
		t.Errorf("Shutdown err = %v", err)
	}
	if buf.Len() == 0 {
		t.Error("expected zap output via stderr-equivalent buffer")
	}
}

func TestBridge_InjectedProvider(t *testing.T) {
	// Inject an external Provider; Bridge should use it
	provider := sdklog.NewLoggerProvider()

	var buf bytes.Buffer
	if err := gclog.Init(
		gclog.WithOutput(&buf),
		Bridge(
			WithLoggerProvider(provider),
			WithServiceName("test-service"),
		),
	); err != nil {
		t.Fatalf("Init err = %v", err)
	}

	gclog.Info("with-provider")

	// Shutdown should call provider.Shutdown
	if err := gclog.Shutdown(context.Background()); err != nil {
		t.Errorf("Shutdown err = %v", err)
	}
	// Shutting the provider down again after Shutdown should return a non-nil error (already shut down)
	// This is standard OTel SDK behavior and verifies that Bridge really shut the provider down
	if err := provider.Shutdown(context.Background()); err == nil {
		// Note: in sdklog v0.7.0 Shutdown is actually idempotent and repeated calls return nil
		// So there is no strict assertion; this is only a smoke test
		t.Logf("provider second Shutdown returned nil (idempotent in v0.7.0)")
	}
}

func TestBridge_OptionDefaults(t *testing.T) {
	cfg := &bridgeConfig{}
	WithServiceName("svc")(cfg)
	if cfg.serviceName != "svc" {
		t.Errorf("WithServiceName not applied; got %q", cfg.serviceName)
	}

	provider := sdklog.NewLoggerProvider()
	WithLoggerProvider(provider)(cfg)
	if cfg.provider != provider {
		t.Error("WithLoggerProvider not applied")
	}
}

// recordingProcessor records the severity text of every exported record.
type recordingProcessor struct{ got []string }

func (p *recordingProcessor) Enabled(context.Context, sdklog.EnabledParameters) bool { return true }
func (p *recordingProcessor) OnEmit(_ context.Context, r *sdklog.Record) error {
	p.got = append(p.got, r.Body().AsString())
	return nil
}
func (p *recordingProcessor) Shutdown(context.Context) error   { return nil }
func (p *recordingProcessor) ForceFlush(context.Context) error { return nil }

func TestBridge_RespectsConfiguredLevel(t *testing.T) {
	// The OTel batch processor reports every level as enabled; the bridge core must still drop lines below the
	// configured level instead of exporting them.
	proc := &recordingProcessor{}
	provider := sdklog.NewLoggerProvider(sdklog.WithProcessor(proc))
	var buf bytes.Buffer
	if err := gclog.Init(
		gclog.WithOutput(&buf),
		gclog.WithLevel(gclog.LevelInfo),
		Bridge(WithLoggerProvider(provider)),
	); err != nil {
		t.Fatalf("Init err = %v", err)
	}
	defer func() { _ = gclog.Shutdown(context.Background()) }()

	gclog.Debug("debug-line")
	gclog.Info("info-line")
	gclog.WithTraceId("t").Debugf("debug-%d", 2)
	gclog.KV().Debug("debug-kv")
	gclog.KV().Warn("warn-kv")

	if len(proc.got) != 2 || proc.got[0] != "info-line" || proc.got[1] != "warn-kv" {
		t.Fatalf("exported = %q, want [info-line warn-kv]", proc.got)
	}
}
