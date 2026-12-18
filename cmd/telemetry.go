package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-toolkit/telemetry/metrics"
	"github.com/giantswarm/mcp-toolkit/telemetry/tracing"
	"github.com/giantswarm/mcp-toolkit/toolpolicy"
	policymcpgo "github.com/giantswarm/mcp-toolkit/toolpolicy/mcpgo"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const serviceName = "toolchain-manager"

// initTelemetry installs the OpenTelemetry tracer and meter providers the
// standard OTEL_* variables configure. OTEL_METRICS_EXPORTER=prometheus
// serves /metrics on OTEL_EXPORTER_PROMETHEUS_PORT; traces go to
// OTEL_EXPORTER_OTLP_ENDPOINT when it is set. A tracing setup failure only
// costs the traces; a metrics setup failure stops the server. The returned
// function flushes both.
func initTelemetry(ctx context.Context) (func(), error) {
	shutdownTracing, err := tracing.Init(ctx, tracing.WithServiceName(serviceName), tracing.WithServiceVersion(version))
	if err != nil {
		slog.Warn("tracing setup failed; serving without traces", "error", err)
		shutdownTracing = func(context.Context) error { return nil }
	}
	shutdownMetrics, err := metrics.Init(ctx, metrics.WithServiceName(serviceName), metrics.WithServiceVersion(version))
	if err != nil {
		flush(shutdownTracing)
		return nil, fmt.Errorf("metrics: %w", err)
	}
	return func() {
		flush(shutdownMetrics)
		flush(shutdownTracing)
	}, nil
}

func flush(shutdown func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = shutdown(ctx)
}

// toolPolicy records mcp_server_operation_duration_seconds per tool and an
// audit record of each call: the tool, its outcome and the validated caller's
// issuer, subject and actor, never argument values or emails. The deadline and
// result limit stay off: tool calls run as long as they did before and return
// whole results.
func toolPolicy() mcpserver.ServerOption {
	return policymcpgo.New(toolpolicy.Options{Timeout: -1, Logger: slog.Default(), User: validatedUser})
}

// validatedUser is the caller mcp-oauth validated, logged by its LogValue.
func validatedUser(ctx context.Context) slog.LogValuer {
	user, ok := handler.UserInfoFromContext(ctx)
	if !ok || user == nil {
		return nil
	}
	return user
}

// traced turns an inbound W3C traceparent into a server span per request,
// the probes excepted.
func traced(h http.Handler) http.Handler {
	return otelhttp.NewHandler(h, "toolchain-manager",
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			return r.Method + " " + r.URL.Path
		}),
		otelhttp.WithFilter(func(r *http.Request) bool {
			return r.URL.Path != "/healthz" && r.URL.Path != "/readyz"
		}),
	)
}
