# Instrumenting applications

All examples use standard OpenTelemetry. Set these variables for every
language (agent on the same host shown; for direct ingestion use the ingest
URL and add the header):

```bash
export OTEL_SERVICE_NAME=checkout
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318      # or https://ingest.<domain>
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
# export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Bearer opk_…"   # direct ingestion only
export OTEL_RESOURCE_ATTRIBUTES=deployment.environment=production,service.version=1.4.2
export OTEL_TRACES_EXPORTER=otlp OTEL_METRICS_EXPORTER=otlp OTEL_LOGS_EXPORTER=otlp
```

Recommended resource attributes: `service.name` (required),
`service.version`, `deployment.environment` (powers the environment filter),
`service.namespace`. Sampling: keep the default (always on) unless traffic is
very high; span metrics are computed from every span the collector receives,
so head sampling reduces their accuracy — prefer
`OTEL_TRACES_SAMPLER=parentbased_traceidratio` with a high ratio.

## Node.js

```bash
npm install --save @opentelemetry/api @opentelemetry/auto-instrumentations-node
node --require @opentelemetry/auto-instrumentations-node/register app.js
```

Instruments HTTP, Express, Fastify, NestJS, gRPC, pg, mysql, mongodb, redis,
ioredis, kafkajs, amqplib, … Custom spans:

```js
const { trace, SpanStatusCode } = require("@opentelemetry/api");
const tracer = trace.getTracer("checkout");
await tracer.startActiveSpan("charge-card", async (span) => {
  try {
    span.setAttribute("payment.provider", "stripe");
    await charge();
  } catch (err) {
    span.recordException(err);
    span.setStatus({ code: SpanStatusCode.ERROR, message: err.message });
    throw err;
  } finally {
    span.end();
  }
});
```

Logs: `pino` / `winston` are correlated automatically (trace_id / span_id) by
the auto-instrumentations.

## Python

```bash
pip install opentelemetry-distro opentelemetry-exporter-otlp
opentelemetry-bootstrap -a install
export OTEL_PYTHON_LOGGING_AUTO_INSTRUMENTATION_ENABLED=true
opentelemetry-instrument python app.py
# gunicorn: opentelemetry-instrument gunicorn -w 4 app:app  (use a post_fork hook for exporters with workers)
```

Django, Flask, FastAPI, requests, httpx, psycopg, SQLAlchemy, redis, celery,
… are instrumented. Custom span:

```python
from opentelemetry import trace
tracer = trace.get_tracer("checkout")
with tracer.start_as_current_span("charge-card") as span:
    span.set_attribute("payment.provider", "stripe")
```

## Java

```bash
curl -L -o opentelemetry-javaagent.jar \
  https://github.com/open-telemetry/opentelemetry-java-instrumentation/releases/latest/download/opentelemetry-javaagent.jar
java -javaagent:./opentelemetry-javaagent.jar -jar app.jar
```

Spring Boot, JAX-RS, JDBC, Hibernate, Kafka, RabbitMQ, gRPC, Logback / Log4j
(log correlation and export), … Annotate custom methods with
`@WithSpan` (`io.opentelemetry.instrumentation:opentelemetry-instrumentation-annotations`).

## Go

```bash
go get go.opentelemetry.io/otel go.opentelemetry.io/otel/sdk \
  go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp \
  go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp
```

```go
func setupTracing(ctx context.Context) (func(context.Context) error, error) {
	exp, err := otlptracehttp.New(ctx) // OTEL_EXPORTER_OTLP_* variables
	if err != nil {
		return nil, err
	}
	res, _ := resource.Merge(resource.Default(), resource.NewWithAttributes(semconv.SchemaURL,
		semconv.ServiceName("checkout"), semconv.DeploymentEnvironment("production")))
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	return tp.Shutdown, nil
}

// HTTP server and client
http.Handle("/", otelhttp.NewHandler(mux, "server"))
client := http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}

// Errors
span := trace.SpanFromContext(ctx)
span.RecordError(err)
span.SetStatus(codes.Error, err.Error())
```

Database: `github.com/XSAM/otelsql` or `github.com/exaring/otelpgx` (pgx);
gRPC: `go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc`;
Echo / Gin: `otelecho` / `otelgin`. Logs: `go.opentelemetry.io/contrib/bridges/otelslog`.

## .NET

```bash
dotnet add package OpenTelemetry.Extensions.Hosting
dotnet add package OpenTelemetry.Exporter.OpenTelemetryProtocol
dotnet add package OpenTelemetry.Instrumentation.AspNetCore
dotnet add package OpenTelemetry.Instrumentation.Http
dotnet add package OpenTelemetry.Instrumentation.SqlClient   # or EntityFrameworkCore
```

```csharp
builder.Services.AddOpenTelemetry()
    .ConfigureResource(r => r.AddService("checkout"))
    .WithTracing(t => t.AddAspNetCoreInstrumentation().AddHttpClientInstrumentation().AddSqlClientInstrumentation().AddOtlpExporter())
    .WithMetrics(m => m.AddAspNetCoreInstrumentation().AddRuntimeInstrumentation().AddOtlpExporter());
builder.Logging.AddOpenTelemetry(l => { l.IncludeScopes = true; l.AddOtlpExporter(); });
```

Zero-code alternative: the OpenTelemetry .NET automatic instrumentation
(`otel-dotnet-auto-install.sh`).

## PHP

```bash
pecl install opentelemetry          # extension, PHP 8.0+
composer require open-telemetry/sdk open-telemetry/exporter-otlp \
  open-telemetry/opentelemetry-auto-laravel   # or -slim, -symfony, -psr18, -pdo …
export OTEL_PHP_AUTOLOAD_ENABLED=true
```

## Ruby

```ruby
# Gemfile
gem "opentelemetry-sdk"
gem "opentelemetry-exporter-otlp"
gem "opentelemetry-instrumentation-all"

# config/initializers/opentelemetry.rb
require "opentelemetry/sdk"
require "opentelemetry/exporter/otlp"
require "opentelemetry/instrumentation/all"
OpenTelemetry::SDK.configure { |c| c.use_all }
```

## Browser (real user monitoring)

Use `@opentelemetry/sdk-trace-web` with the OTLP/HTTP exporter. Browsers
cannot keep secrets: send to an agent with `receivers.otlp.cors_origins`, or
to the ingest endpoint with a dedicated, low-privilege ingestion key and
`ingest.cors_origins`. Propagate `traceparent` to your backend (CORS:
`Access-Control-Allow-Headers: traceparent`).

## Existing OpenTelemetry Collector

```yaml
exporters:
  otlphttp/observepilot:
    endpoint: https://ingest.<domain>
    headers:
      Authorization: Bearer ${env:OBSERVEPILOT_INGEST_KEY}
service:
  pipelines:
    traces:  { receivers: [otlp], processors: [batch], exporters: [otlphttp/observepilot] }
    metrics: { receivers: [otlp], processors: [batch], exporters: [otlphttp/observepilot] }
    logs:    { receivers: [otlp], processors: [batch], exporters: [otlphttp/observepilot] }
```

On a host with an agent use `endpoint: http://localhost:4318` and no header.

## Semantic conventions that unlock features

| Feature | Attributes |
|---|---|
| Operations / endpoints | span name, `http.route` |
| HTTP status filters | `http.response.status_code` (or legacy `http.status_code`) |
| Database calls, DB nodes on the map | `db.system`, `db.name` / `db.namespace`, `db.operation` |
| External calls | `server.address`, `peer.service`, `rpc.system` |
| Messaging | `messaging.system`, `messaging.destination.name` |
| Environment filter | resource `deployment.environment` |
| Exceptions | span event `exception` with `exception.type`, `exception.message`, `exception.stacktrace` |
| Logs ↔ traces | log records with trace / span context |
